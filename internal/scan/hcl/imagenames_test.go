// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

func module(inputs ...string) files {
	return files{"main.tf": "module \"m\" {\n  " + strings.Join(inputs, "\n  ") + "\n}\n"}
}

func TestImageInputsOfAModuleByName(t *testing.T) {
	wantComponents(t, module(
		`container_image = "node:26.3.0"`,
		`docker_image    = "acme/app"`,
		`web_image_uri   = "ghcr.io/acme/web:1.2"`,
		`sidecar_image   = "${data.aws_caller_identity.x.id}.dkr.ecr.eu-west-1.amazonaws.com/node:26.3.8"`,
		`job_image       = "php"`,
		`base_image      = "nodejs"`,
	), "main.tf:2 image node 26.3.0", "main.tf:3 image app ?", "main.tf:4 image web 1.2", "main.tf:5 image node 26.3.8",
		"main.tf:6 image php ?", "main.tf:7 image node ?")
}

func TestImageNameAndTagInputsAreOneImage(t *testing.T) {
	for _, tc := range []struct{ name, tag, want, raw string }{
		{`image_name = "node"`, `image_tag = "26.3.3"`, "main.tf:3 image node 26.3.3", "node:26.3.3"},
		{`image_repository = "ghcr.io/acme/app"`, `image_tag = "1.2"`, "main.tf:3 image app 1.2", "ghcr.io/acme/app:1.2"},
		{`image_repo = "worker"`, `image_tag = 7`, "main.tf:3 image worker 7", "worker:7"},
		{`web_image_name = "worker"`, `web_image_tag = "1.2"`, "main.tf:3 image worker 1.2", "worker:1.2"},
		{`web_image_repository = "node"`, `web_image_tag = var.tag`, "main.tf:3 image node ?", "node:var.tag"},
		{`container_image = "node"`, `container_image_tag = "26.1.0"`, "main.tf:3 image node 26.1.0", "node:26.1.0"},
		{`image_name = "acme/app"`, `image_tag = "sha256:` + strings.Repeat("a", 64) + `"`, "main.tf:3 image app ?", "acme/app:sha256:" + strings.Repeat("a", 64)},
		{`image_name = "node:26.1.0"`, `image_tag = "9"`, "main.tf:2 image node 26.1.0", "node:26.1.0"},
		{`web_image_name = "node"`, `image_tag = "26.3.3"`, "main.tf:2 image node ?", "node"},
		{`image_repository = "acme/app"`, `image_tag = null`, "main.tf:2 image app ?", "acme/app"},
		{`image_name = "worker"`, `replicas = 2`, "", ""},
	} {
		f := module(tc.name, tc.tag)
		if tc.want == "" {
			wantComponents(t, f)
			continue
		}
		if c := only(t, f); show(c) != tc.want || c.Raw != tc.raw {
			t.Errorf("%s, %s: got %s, raw %q", tc.name, tc.tag, show(c), c.Raw)
		}
	}
}

func TestImageNameWithAlternativesKeepsItsTag(t *testing.T) {
	wantComponents(t, module(`image_name = var.x ? "node" : "php"`, `image_tag = "8.2"`), "main.tf:3 image node 8.2?", "main.tf:3 image php 8.2?")
}

func TestImageInputsInsideObjectsAndLists(t *testing.T) {
	wantComponents(t, module(
		`web  = { container_image = "node:26.1.0" }`,
		`jobs = [{ image_name = "node", image_tag = "26.2.0" }, { image_name = "php", image_tag = "8.2" }]`,
		`container_definitions = { app = { image_repository = "node", image_tag = "26.3.0" } }`,
		`services = local.services`,
	).with("l.tf", "locals {\n  services = { a = { docker_image = \"redis:7\" } }\n}"),
		"l.tf:2 image redis 7", "main.tf:2 image node 26.1.0", "main.tf:3 image node 26.2.0", "main.tf:3 image php 8.2", "main.tf:4 image node 26.3.0")
}

func TestImageInputsOfTerragrunt(t *testing.T) {
	f := files{"live/svc/terragrunt.hcl": `locals {
  registry = "registry.acme.io"
  account  = get_aws_account_id()
}
inputs = {
  container_image  = "${local.registry}/base/node:26.3.7"
  sidecar_image    = "${local.account}.dkr.ecr.eu-west-1.amazonaws.com/node:26.3.8"
  image_repository = "node"
  image_tag        = "26.3.9"
}`}
	wantComponents(t, f, "live/svc/terragrunt.hcl:6 image node 26.3.7", "live/svc/terragrunt.hcl:7 image node 26.3.8", "live/svc/terragrunt.hcl:9 image node 26.3.9")
}

func TestImageInputFromForEachIsReportedOnceWhereItIsWritten(t *testing.T) {
	wantComponents(t, module(
		`container_image = each.value.container_image`,
		`image_name      = each.value.image_name`,
		`image_tag       = each.value.image_tag`,
		`for_each        = { a = { container_image = "redis:7", image_name = "node", image_tag = "26.1.0" } }`,
	), "main.tf:5 image node 26.1.0", "main.tf:5 image redis 7")
}

func TestWhatIsNoContainerImageIsLeftOut(t *testing.T) {
	for _, input := range []string{
		`container_image = "ami-0abcdef1234567890"`, `image = "ami-0abcdef1234567890"`, `app_image = "https://acme.io/app:1.2"`,
		`logo_image = "assets/logo.png"`, `logo_image = "assets/logo.png?v=1:2"`, `disk_image = "acme/golden.qcow2"`, `web_image = "hero-banner"`,
		`app_image = "debian-cloud/debian-12"`, `image = "projects/debian-cloud/global/images/family/debian-12"`,
		`app_image = "Canonical:0001-com-ubuntu-server-jammy:22_04-lts:latest"`, `app_image = "ubuntu-22.04"`, `app_image = ""`, `app_image = true`,
		`source_image = "debian-cloud/debian-12"`, `os_image = "acme/debian"`, `machine_image = "acme/debian"`, `vm_image = "acme/debian"`,
		`node_image = "acme/debian"`, `gke_node_image = "acme/debian"`, `boot_image = "acme/debian"`, `os_image = "java"`, `vm_image_name = "acme/debian"`,
	} {
		wantComponents(t, module(input))
		wantWarnings(t, module(input))
	}
}

func TestContainerImageUnderANameForMachineImagesIsKept(t *testing.T) {
	wantComponents(t, module(`node_image = "node:26.1.0"`, `os_image_name = "acme/os"`, `os_image_tag = "1.2"`),
		"main.tf:2 image node 26.1.0", "main.tf:4 image os 1.2")
}

func TestImageNamesOfResourcesAreNotRead(t *testing.T) {
	comps, _ := hcl.Extract(files{"main.tf": "resource \"x\" \"y\" {\n  container_image = \"node:26.1.0\"\n  image_name = \"acme/app\"\n}"}.repo())
	if len(comps) != 0 {
		t.Errorf("got %+v", comps)
	}
}
