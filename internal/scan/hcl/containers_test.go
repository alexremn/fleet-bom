// SPDX-License-Identifier: Apache-2.0

package hcl_test

import "testing"

func ecs(definitions string) string {
	return "resource \"aws_ecs_task_definition\" \"app\" {\n  container_definitions = " + definitions + "\n}\n"
}

func TestImagesInsideJsonencode(t *testing.T) {
	comps := wantComponents(t, files{"ecs.tf": ecs(`jsonencode([
    {
      name  = "app"
      image = "node:26.9.0-slim"
    },
    {
      "image" : "public.ecr.aws/docker/library/node:24-alpine"
    },
    { image = "${aws_ecr_repository.x.repository_url}/node:${var.tag}" },
    local.sidecar,
    merge(local.base, { image = "redis:7" }),
  ])`) + `locals {
  sidecar = {
    image = "envoyproxy/envoy:v1.31.0"
  }
  base = { cpu = 1 }
}`},
		"ecs.tf:5 image node 26.9.0-slim", "ecs.tf:8 image node 24-alpine", "ecs.tf:10 image node ?",
		"ecs.tf:12 image redis 7", "ecs.tf:17 image envoy v1.31.0")
	if c := comps[2]; c.Via != "aws_ecr_repository.x.repository_url is not known statically" ||
		c.Raw != "${aws_ecr_repository.x.repository_url}/node:${var.tag}" || c.Qualified != "node" {
		t.Errorf("got %+v", c)
	}
	if comps[0].Raw != "node:26.9.0-slim" || comps[0].Qualified != "docker.io/library/node" {
		t.Errorf("got %+v", comps[0])
	}
}

func TestImagesInsideAHeredoc(t *testing.T) {
	f := files{"ecs.tf": ecs(`<<-DEF
    [
      {
        "name": "app",
        "cpu": ${var.cpu},
        "environment": ${jsonencode(var.env)},
        "image": "node:${var.tag}"
      },
      { "image": "${local.proxy}" }
    ]
  DEF`) + `
variable "tag" { default = "26.1.0" }
locals { proxy = "envoyproxy/envoy:v1.31.0" }`}
	comps := wantComponents(t, f, "ecs.tf:8 image node 26.1.0", "ecs.tf:10 image envoy v1.31.0")
	if comps[0].Via != "var.tag" || comps[1].Via != "local.proxy" {
		t.Errorf("via %q, %q", comps[0].Via, comps[1].Via)
	}
	wantWarnings(t, f)
}

func TestHeredocWithDirectivesKeepsWhatCanBeRead(t *testing.T) {
	f := files{"ecs.tf": ecs(`<<DEF
[
  { "image": "node:26.1.0" }
  %{ if var.debug }
  , { "image": "busybox:1" }
  %{ else }
  , { "image": "busybox:2" }
  %{ endif }
  ${var.x ? ",{\"image\": \"redis:7\"}" : ""}
]
DEF`)}
	wantComponents(t, f, "ecs.tf:4 image node 26.1.0", "ecs.tf:6 image busybox 1", "ecs.tf:8 image busybox 2",
		"ecs.tf:10 image redis 7")
	wantWarnings(t, f, "unresolved ecs.tf:5 ~ conditional", "unresolved ecs.tf:10 ~ conditional")
}

func TestHeredocLoopsKeepTheirImages(t *testing.T) {
	f := files{"ecs.tf": ecs(`<<DEF
[
  %{ for i, name in var.names ~}
  {
    "name": "${name}",
    "image": "node:26.1.0"
  }%{ if i < 3 },%{ endif }
  %{ endfor ~}
]
DEF`)}
	wantComponents(t, f, "ecs.tf:7 image node 26.1.0")
	wantWarnings(t, f, "unresolved ecs.tf:4 ~ for expression")
}

func TestHeredocElementThatIsAnExpressionIsANote(t *testing.T) {
	f := files{"ecs.tf": ecs(`"[${module.app.json},${module.log.json}]"`)}
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved ecs.tf:2 ~ module.app.json is not known statically, module.log.json")
}

func TestBrokenContainerJSONIsNotAClean(t *testing.T) {
	wantWarnings(t, files{"ecs.tf": ecs("<<DEF\n[\n  { \"image\": \"node:26\" ]\nDEF")}, "parse-error ecs.tf:4 ~ JSON")
}

func TestContainerDefinitionsFromAFileAreANote(t *testing.T) {
	for _, expr := range []string{`file("x.json")`, `templatefile("x.json", { tag = 1 })`, `module.x.json`, `var.definitions`} {
		f := files{"ecs.tf": ecs(expr)}
		wantComponents(t, f)
		wantWarnings(t, f, "unresolved ecs.tf:2 ~ container_definitions")
	}
}

func TestContainerDefinitionsThroughReferencesLoopsAndConditions(t *testing.T) {
	wantComponents(t, files{"ecs.tf": ecs(`local.json`) + `locals {
  json = jsonencode(var.debug ? local.list : [for c in local.apps : merge(c, { cpu = 1 })])
  list = [{ image = "node:26.1.0" }]
  apps = {
    a = { image = "php:8.2" }
  }
}`}, "ecs.tf:6 image node 26.1.0", "ecs.tf:8 image php 8.2")
}

func TestUnresolvedImageNameIsANote(t *testing.T) {
	f := files{"ecs.tf": ecs("jsonencode([{\n    image = var.image\n  }])")}
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved ecs.tf:3 ~ var.image has no default")
}

func TestEveryImageAConditionCanChooseIsReportedAsUnknown(t *testing.T) {
	f := files{"ecs.tf": ecs("jsonencode([{\n    image = var.x ? \"node:26.1.0\" : coalesce(var.i, local.images[var.env])\n  }])") +
		`locals { images = { a = "php:8.2", b = "redis" } }`}
	wantComponents(t, f, "ecs.tf:3 image node 26.1.0?", "ecs.tf:3 image php 8.2?", "ecs.tf:3 image redis ?")
	wantWarnings(t, f, "unresolved ecs.tf:3 ~ var.i has no default")
}

func TestModuleContainerDefinitions(t *testing.T) {
	f := files{"ecs.tf": `module "svc" {
  source = "terraform-aws-modules/ecs/aws//modules/service"
  container_definitions = {
    app = {
      image = "node:26.1.0"
    }
    (local.name) = { image = "fluent/fluent-bit:3" }
    log = module.log.definition
  }
}
locals { name = "x" }`}
	wantComponents(t, f, "ecs.tf:5 image node 26.1.0", "ecs.tf:7 image fluent-bit 3")
	wantWarnings(t, f, "unresolved ecs.tf:8 ~ module.log.definition")
}

func TestCloudRunContainersAtAnyDepth(t *testing.T) {
	f := files{"run.tf": `resource "google_cloud_run_service" "a" {
  template {
    spec {
      containers {
        image = "gcr.io/acme/node:26.1.0"
      }
    }
  }
}
resource "google_cloud_run_v2_job" "b" {
  template {
    template {
      containers { image = var.image }
    }
  }
}
resource "google_cloud_run_v2_service" "c" {
  template {
    dynamic "containers" {
      for_each = local.containers
      content {
        image = containers.value.image
      }
    }
  }
}
resource "google_cloud_run_v2_worker_pool" "d" {
  template {
    containers { image = "python:3" }
  }
}
variable "image" { default = "node:24" }
locals {
  containers = [
    { image = "php:8.2" },
  ]
}`}
	wantComponents(t, f, "run.tf:5 image node 26.1.0", "run.tf:13 image node 24", "run.tf:29 image python 3",
		"run.tf:35 image php 8.2")
	wantWarnings(t, f)
}

func TestContainerDefinitionsNestedInModuleArguments(t *testing.T) {
	wantComponents(t, files{"ecs.tf": `module "ecs" {
  source   = "terraform-aws-modules/ecs/aws"
  services = merge(local.services, {
    web = {
      image                 = "redis:7"
      container_definitions = { app = { image = "node:26.1.0" } }
    }
  })
}
locals {
  services = { api = { container_definitions = { app = { image = "php:8.2" } } } }
}`}, "ecs.tf:5 image redis 7", "ecs.tf:6 image node 26.1.0", "ecs.tf:11 image php 8.2")
}

func TestContainerDefinitionsChosenByAnUnknownKey(t *testing.T) {
	wantComponents(t, files{"ecs.tf": ecs("jsonencode(local.env[var.env].containers)") + `locals {
  env = {
    prod = { containers = [{ Image = "node:26.1.0" }] }
    dev  = { containers = [{ image = local.images[var.env] }] }
  }
  images = { dev = "php:8.2" }
}`}, "ecs.tf:6 image node 26.1.0", "ecs.tf:7 image php 8.2?")
}

func TestContainersEncodedInsideAJSONString(t *testing.T) {
	wantComponents(t, files{"ecs.tf": ecs(`"[${jsonencode({ image = "node:26.1.0" })},${jsonencode(local.b)}]"`) + `locals {
  b = { image = "php:8.2" }
}`}, "ecs.tf:2 image node 26.1.0", "ecs.tf:5 image php 8.2")
}

func TestImagesOfAnyResourceOrModule(t *testing.T) {
	f := files{"main.tf": `resource "kubernetes_deployment" "a" {
  spec {
    template {
      spec {
        init_container { image = "busybox:1.36" }
        container {
          image = "node:${var.tag}"
        }
      }
    }
  }
}
resource "kubernetes_manifest" "b" {
  manifest = { spec = { containers = [{ image = "php:8.2" }] } }
}
resource "aws_lambda_function" "c" {
  image_uri = "123.dkr.ecr.eu-west-1.amazonaws.com/node:26.1.0"
}
module "d" {
  source = "./service"
  image  = "node:24"
  web    = { image_uri = local.image }
}
resource "helm_release" "e" {
  values = [yamlencode({ web = { image = { image = "redis:7", tag = 1 } } })]
}
locals { image = "golang:1.26" }`}
	wantComponents(t, f, "main.tf:5 image busybox 1.36", "main.tf:7 image node ?", "main.tf:14 image php 8.2",
		"main.tf:17 image node 26.1.0", "main.tf:21 image node 24", "main.tf:22 image go 1.26", "main.tf:25 image redis 7")
	wantWarnings(t, f)
}

func TestUnresolvedImagesAreNotesOnlyInContainers(t *testing.T) {
	f := files{"main.tf": `resource "azurerm_linux_virtual_machine" "vm" {
  image = data.azurerm_image.x.id
}
module "vm" {
  image = var.image
}
resource "google_compute_instance" "vm" {
  boot_disk { image = "not an image" }
  image = true
}
resource "kubernetes_pod" "a" {
  spec {
    container { image = var.image }
  }
}
module "fn" {
  image_uri = var.image
}`}
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved main.tf:13 ~ var.image", "unresolved main.tf:17 ~ var.image")
}

func TestImageFromForEachIsReportedOnceWhereItIsWritten(t *testing.T) {
	f := files{"main.tf": `resource "kubernetes_deployment" "a" {
  for_each = local.apps
  spec {
    container { image = each.value.image }
  }
}
resource "kubernetes_pod" "b" {
  spec {
    dynamic "container" {
      for_each = local.apps
      iterator = c
      content { image = c.value.image }
    }
  }
}
module "c" {
  for_each = { x = { ref = "redis:7" } }
  image    = each.value.ref
}
locals {
  apps = {
    web = { image = "node:26.1.0" }
    job = { image = "php:8.2" }
  }
}`}
	wantComponents(t, f, "main.tf:18 image redis 7?", "main.tf:22 image node 26.1.0", "main.tf:23 image php 8.2")
	wantWarnings(t, f)
}
