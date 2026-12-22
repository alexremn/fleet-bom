// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

const canary = "CANARY"

// secretFiles hold the canary in every place of a file that is read.
var secretFiles = map[string]string{
	"plain":        canary + "-s3cret",
	"lines":        "a\n" + canary + "=1\n[x]\n",
	"git config":   "[remote \"origin\"]\n\turl = https://user:" + canary + "@example.org/x.git\n",
	"quoted":       `"` + canary + `"`,
	"neighbour":    `[{"image": "node:26.1.0", "secret": "` + canary + `", "` + canary + `": "x"}]`,
	"image":        `[{"image": "` + canary + `"}, {"image": "https://u:` + canary + `@h/x"}, {"image": "a/` + canary + `:1"}, {"image": "u:` + canary + `@h"}]`,
	"long image":   `[{"image": "a` + strings.Repeat("a", 400) + `:` + canary + `"}]`,
	"broken":       `[{"image": "node:26.1.0", "x": ` + canary + `}]`,
	"gate":         "kubelet --feature-gates=" + canary + "=x,NodeSwap=" + canary + ",a" + canary + "\nfeatureGates:\n  " + canary + ": " + canary + "\n",
	"template":     "${" + canary + "}\n%{ if " + canary + " }${jsonencode([{ image = \"" + canary + "\" }])}%{ endif }\n--feature-gates=${" + canary + "}",
	"objects":      `${jsonencode([{ image = "a/` + canary + `", container_definitions = "` + canary + `" }, { image = ` + canary + `.x }])}`,
	"interpolated": `[{"image": "${` + canary + `}:1"}, {"image": "node:${` + canary + `["` + canary + `"]}"}, ${` + canary + `(1)}]`,
}

// places are the arguments that are read for a component, for an expression.
var places = []string{
	`resource "aws_eks_cluster" "c" { version = %s }`,
	`resource "aws_eks_node_group" "c" { version = %s }`,
	`module "eks" { cluster_version = %s }`,
	`module "c" { cluster_version = %s }`,
	`module "c" { source = %s }`,
	`module "c" { eks_version = %s }`,
	`provider "aws" { version = %s }`,
	`terraform {
  required_providers {
    aws = { source = "a/b", version = %s }
  }
}`,
	`terraform {
  required_providers {
    aws = { source = %s }
  }
}`,
	`resource "aws_db_instance" "c" { engine = %s }`,
	`module "c" {
  engine         = "postgres"
  engine_version = %s
}`,
	`resource "aws_lambda_function" "c" { runtime = %s }`,
	`resource "aws_lambda_function" "c" { image_uri = %s }`,
	`resource "google_cloud_run_service" "c" { image = %s }`,
	`module "c" { container_image = %s }`,
	`module "c" {
  image_name = "acme/app"
  image_tag  = %s
}`,
	`module "c" {
  x = [{ image_repository = %s, image_tag = "1.2" }]
}`,
	`resource "aws_ecs_task_definition" "c" { container_definitions = %s }`,
	`resource "aws_ecs_task_definition" "c" { container_definitions = jsonencode([{ image = %s }]) }`,
	`module "c" { container_definitions = { web = { image = %s } } }`,
	`resource "aws_instance" "c" { user_data = %s }`,
	`data "cloudinit_config" "c" {
  part {
    content = %s
  }
}`,
	`locals { x = { featureGates = %s } }`,
	`locals { x = { featureGates = { NodeSwap = %s } } }`,
	`locals { x = ["--feature-gates", %s] }`,
	`locals { x = "--feature-gates=${%s}" }`,
	`resource "helm_release" "c" {
  set {
    name  = "featureGates"
    value = %s
  }
}`,
	`resource "helm_release" "c" {
  set {
    name  = %s
    value = "A=true"
  }
}`,
	`resource "helm_release" "c" { chart = %s }`,
	`resource "helm_release" "c" {
  chart   = "redis"
  version = %s
}`,
	`module "c" { engine = %s }`,
	`module "c" { eks = { cluster_version = %s } }`,
	`module "c" { x = [{ (%s) = { cluster_version = "1.28" } }] }`,
	`inputs = { cluster_version = %s }`,
	`inputs = { clusters = { a = { kubernetes_version = %s } } }`,
}

// carriers pass the content of a file on.
var carriers = []string{
	`file("s.txt")`, `"${file("s.txt")}"`, `"x-${file("s.txt")}"`, `filebase64("s.txt")`, `templatefile("s.txt", {})`,
	`local.secret`, `local.secret.image`, `local.secrets["a"]`, `var.x ? file("s.txt") : "b"`,
	`trimspace(file("s.txt"))`, `format("%%s", file("s.txt"))`, `join("", [file("s.txt")])`, `base64encode(file("s.txt"))`,
	`jsondecode(file("s.txt"))`, `jsondecode(file("s.txt")).x`, `yamldecode(file("s.txt"))`, `jsonencode(yamldecode(file("s.txt")))`,
	`templatefile("t.tpl", { v = file("s.txt") })`, `templatefile("t.tpl", { v = local.secret })`, `file(file("s.txt"))`,
}

func TestTextOfAFileIsNeverShown(t *testing.T) {
	for name, content := range secretFiles {
		for _, place := range places {
			for _, carrier := range carriers {
				config := fmt.Sprintf(place, strings.ReplaceAll(carrier, "%%", "%"))
				locals := "\nlocals {\n  secret  = file(\"s.txt\")\n  secrets = { a = file(\"s.txt\") }\n}\n"
				f := files{
					"main.tf": config + locals, "terragrunt.hcl": config + locals, "s.txt": content,
					"t.tpl": "[{\"image\": \"${v}\"}, ${v}]\n--feature-gates=${v}\n${v}",
				}
				comps, warnings := hcl.Extract(f.repo())
				for _, w := range warnings {
					if w.Code == model.WarnParse && !strings.Contains(w.Message, "container_definitions") {
						t.Fatalf("%s: %+v", config, w)
					}
				}
				if shown := fmt.Sprint(lines(comps), warnings); strings.Contains(strings.ToUpper(shown), canary) {
					t.Errorf("%s in %s: shown in %s", name, config, shown)
				}
			}
		}
	}
}

func TestImageNextToASecretIsStillFound(t *testing.T) {
	f := files{"main.tf": ecs(`file("s.txt")`), "s.txt": secretFiles["neighbour"]}
	wantComponents(t, f, "s.txt:1 image node 26.1.0")
	wantWarnings(t, f)
}

func TestFieldOfAFileThatHoldsSomethingElseIsANote(t *testing.T) {
	f := files{"main.tf": ecs(`file("s.txt")`), "s.txt": `[{"image": "https://u:p@h/x"}]`}
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved s.txt:1 ~ not shown")
	f = files{"main.tf": ecs(`file("s.txt")`), "s.txt": "x\ny"}
	wantComponents(t, f)
	wantWarnings(t, f, "parse-error s.txt:1 ~ not readable as JSON")
}

func TestHiddenAndExcludedFilesAreNeverRead(t *testing.T) {
	for _, path := range []string{
		"../.git/config", "../.GIT/config", "../.env", "./x/../../.env", "${path.module}/../.aws/credentials", ".terraform/x.json",
		"../node_modules/x.json", "../Vendor/x.json", "..\\\\.env", "../GIT~1/config",
	} {
		f := files{"svc/main.tf": ecs(`file("`+path+`")`) + "resource \"aws_instance\" \"a\" {\n  user_data = file(\"" + path + "\")\n}"}
		repo := f.repo()
		read := repo.Read
		repo.Read = func(name string) ([]byte, error) {
			if name != "svc/main.tf" {
				t.Errorf("%s: read %q", path, name)
			}
			return read(name)
		}
		comps, warnings := hcl.Extract(repo)
		if len(comps) != 0 || len(warnings) != 2 {
			t.Errorf("%s: got %+v, %+v", path, comps, warnings)
		}
	}
}
