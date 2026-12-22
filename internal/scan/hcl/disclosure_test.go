// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
	"github.com/alexremn/fleet-bom/internal/version"
)

// secrets are values that must not be shown, as far as anything can tell. The
// last two are accepted as versions but are longer than any.
var secrets = []string{
	canary + "s3cret", "canary", "canary7", "ghp_canary1", "26-" + canary, "26.1.0-canary0123456789abcdef", "a/canary:1.2.3", "canary=true", "Canary1x",
	`{\"image\": \"canary\"}`, "node:canary-x9", "nodejs26.x-canary", "1234567890123456", "1.2.3." + strings.Repeat("4.", 40) + "5",
}

// homes are the files a secret can come from; %s is the value in quotes.
var homes = map[string]files{
	"tfvars":      {"terraform.tfvars": "s = %s\no = { token = %s }\nl = [%s]\n"},
	"auto tfvars": {"x.auto.tfvars": "s = %s\no = { token = %s }\nl = [%s]\n"},
	"json":        {"terraform.tfvars.json": `{"s": %s, "o": {"token": %s}, "l": [%s]}`},
	"var-file":    {"env/prod.tfvars": "s = %s\no = { token = %s }\nl = [%s]\n"},
	"default":     {"v.tf": "variable \"s\" { default = %s }\nvariable \"o\" { default = { token = %s } }\nvariable \"l\" { default = [%s] }\n"},
	"env.hcl":     {"env.hcl": "locals {\n  s = %s\n  o = { token = %s }\n  l = [%s]\n}\n"},
}

// uses are the ways an expression can refer to it.
var uses = []string{
	`var.s`, `"${var.s}"`, `"x${var.s}"`, `"1.${var.s}"`, `"26-${var.s}"`, `"26.1.0-${var.s}"`, `"${var.s}.1"`, `"node:${var.s}"`, `"${var.s}:1.2"`, `"node@sha256:${var.s}"`, `"${var.s}/node:26"`,
	`"nodejs26.${var.s}"`, `"${var.s}=true"`, `"NodeSwap=${var.s}"`, `"${var.s}-${var.unknown}"`, `local.s`, `"node:${local.s}"`, `local.copy`,
	`var.o.token`, `var.o["token"]`, `var.l[0]`, `var.o[var.s]`, `local.table[var.s]`, `local.table[local.s]`, `var.x ? var.s : "1.2"`,
	`coalesce(var.x, var.s)`, `lookup(var.o, "token", "1")`, `lookup(var.o, var.s, "1")`, `try(var.s, "1")`, `element(var.l, 0)`,
	`trimspace(var.s)`, `lower(var.s)`, `format("%%s", var.s)`, `join(":", ["node", var.s])`, `jsondecode(var.s).x`, `file(var.s)`,
	`file("${var.s}.txt")`, `templatefile("t.tpl", { v = var.s })`, `var.l`, `var.o`, `include.root.locals.s`, `dependency.x.outputs.s`,
	`local.env.locals.s`, `local.env.inputs.s`, `jsonencode([{ image = var.s }])`, `[for t in var.l : { image = t }]`,
	`"[{\"image\": \"${var.s}\"}]"`, `"[{\"image\": \"node:${var.s}\"}]"`, `"[${var.s}]"`, `{ image = var.s }`, `{ (var.s) = true }`, `{ (local.s) = "true" }`,
}

const ownLocals = `
locals {
  s     = var.s
  copy  = local.s
  table = { a = 1 }
  env   = read_terragrunt_config("env.hcl")
}
`

// secretRepo has one place filled with every use. A place that can be there
// only once gets a directory per use.
func secretRepo(place, home, secret string) files {
	f := files{"t.tpl": "[{\"image\": \"${v}\"}]"}
	for name, content := range homes[home] {
		f[name] = strings.ReplaceAll(content, "%s", `"`+secret+`"`)
	}
	var all strings.Builder
	for i, use := range uses {
		config := strings.Replace(place, "%s", strings.ReplaceAll(use, "%%", "%"), 1) + "\n"
		if strings.HasPrefix(place, "inputs") {
			f[strconv.Itoa(i)+"/terragrunt.hcl"] = config + strings.Replace(ownLocals, "var.s", `"`+secret+`"`, 1)
		}
		all.WriteString(config)
	}
	if !strings.HasPrefix(place, "inputs") {
		f["main.tf"] = all.String() + ownLocals
	}
	return f
}

func TestValueOfAReferenceIsNotShownUnlessItIsAVersion(t *testing.T) {
	for home := range homes {
		t.Run(home, func(t *testing.T) {
			t.Parallel()
			for _, secret := range secrets {
				checkNotShown(t, home, secret)
			}
		})
	}
}

func checkNotShown(t *testing.T, home, secret string) {
	t.Helper()
	// Committed code may name an image in lower case.
	isImageName := home == "default" && strings.ToLower(secret) == secret
	for _, place := range places {
		comps, warnings := hcl.Extract(secretRepo(place, home, secret).repo())
		for _, shown := range append(lines(comps), lines(warnings)...) {
			if isImageName && strings.Contains(shown, "Kind:image") || strings.Contains(shown, "File:v.tf") {
				continue
			}
			lower := strings.ToLower(shown)
			if strings.Contains(lower, "canary") || strings.Contains(lower, "1234567890") || strings.Contains(lower, "4.4.4") {
				t.Errorf("%s in %s: shown in %s", secret, place, shown)
			}
		}
		for _, w := range warnings {
			if w.Code == model.WarnParse && !strings.Contains(w.Message, "container_definitions") {
				t.Fatalf("%s: %+v", place, w)
			}
		}
	}
}

func lines[T any](items []T) []string {
	out := make([]string, len(items))
	for i, item := range items {
		if c, ok := any(item).(model.Component); ok {
			c.Hidden = "" // the only field that may hold a secret
			out[i] = fmt.Sprintf("%+v", c)
			continue
		}
		out[i] = fmt.Sprintf("%+v", item)
	}
	return out
}

func TestHiddenVersionIsStillAPossibleFinding(t *testing.T) {
	const secret = `s = "ghp_abc"`
	for place, want := range map[string]string{
		`resource "aws_eks_cluster" "c" { version = var.s }`:                                         "platform eks ?",
		`module "c" { cluster_version = var.s }`:                                                     "platform eks ?",
		`provider "aws" { version = var.s }`:                                                         "terraform-provider hashicorp/aws ?",
		"resource \"aws_db_instance\" \"c\" {\n  engine = \"postgres\"\n  engine_version = var.s\n}": "platform postgres ?",
		`resource "aws_lambda_function" "c" { image_uri = "acme/node:${var.s}" }`:                    "image node ?",
		ecs(`"[{\"image\": \"node:${var.s}\"}]"`):                                                    "image node ?",
		ecs(`templatefile("t.tpl", { v = var.s })`):                                                  "image node ?",
	} {
		f := files{"main.tf": place, "terraform.tfvars": secret, "t.tpl": `[{"image": "node:${v}"}]`}
		comps, _ := hcl.Extract(f.repo())
		if len(comps) != 1 || !strings.HasSuffix(show(comps[0]), want) {
			t.Errorf("%s: got %+v", place, comps)
			continue
		}
		constraint, err := version.ParseConstraint(">=1 <99")
		if err != nil {
			t.Fatal(err)
		}
		if got := version.Match(comps[0].Spec, constraint); got.Outcome != version.Possible || !strings.Contains(got.Reason, "not a version, not shown") {
			t.Errorf("%s: %+v", place, got)
		}
	}
}

func TestReasonOfAHiddenVersionNamesTheReference(t *testing.T) {
	c := only(t, files{"main.tf": `resource "aws_eks_cluster" "a" { version = var.api_token }`, "terraform.tfvars": `api_token = "ghp_abc"`})
	if c.Spec.Reason() != "value of var.api_token is not a version, not shown" || c.Version != "" || c.Raw != "var.api_token" {
		t.Errorf("got %+v", c)
	}
}

func TestVersionsThatComeThroughAReferenceAreShown(t *testing.T) {
	for _, v := range []string{"1.31", "v1.31.2", "26.1.0-alpine3.19", "8.0.mysql_aurora.3.05.2", "3.12-slim-bookworm", "1.2.3-rc1", "1.29.4-gke.1200"} {
		c := only(t, files{"main.tf": `resource "aws_lambda_function" "c" { image_uri = "acme/app:${var.v}" }`, "terraform.tfvars": `v = "` + v + `"`})
		if c.Version != v || c.Name != "app" {
			t.Errorf("%s: got %+v", v, c)
		}
	}
	for _, v := range []string{"~> 5.80", ">= 4.0, < 6.0", "5.x", "= 5.1.0", "!= 5.2, ~> 5.0"} {
		c := only(t, files{"main.tf": `provider "aws" { version = local.v }`, "l.tf": `locals { v = "` + v + `" }`})
		if c.Version != v || !c.Spec.Known() {
			t.Errorf("%s: got %+v", v, c)
		}
	}
	c := only(t, files{"main.tf": `resource "aws_lambda_function" "c" { image_uri = "node:${var.v}" }`, "terraform.tfvars": `v = "latest"`})
	if c.Version != "latest" {
		t.Errorf("alias: got %+v", c)
	}
}

func TestImageNameThatComesThroughAReference(t *testing.T) {
	for _, tc := range []struct{ image, variables, defaults, want, qualified, hidden string }{
		{"var.i", "", `"acme/app:1.2"`, "image app 1.2", "docker.io/acme/app", ""},
		{"var.i", "", `"Acme/App:1.2"`, "image var.i 1.2", "var.i", "docker.io/acme/app"},
		{"var.i", `"acme/app:1.2"`, `""`, "image var.i 1.2", "var.i", "docker.io/acme/app"},
		{"var.i", `"gcr.io/distroless/nodejs22-debian12"`, `""`, "image var.i 22", "var.i", "gcr.io/distroless/nodejs22-debian12"},
		{"var.i", `"registry.acme.io/library/node:26.1.0"`, `""`, "image node 26.1.0", "node", "registry.acme.io/library/node"},
		{"var.i", `"envoyproxy/envoy:v1.31.0"`, `""`, "image envoy v1.31.0", "envoy", "docker.io/envoyproxy/envoy"},
		{`"${var.i}/acme/app:1.2"`, `"123.dkr.ecr.eu-west-1.amazonaws.com"`, `""`, "image app 1.2", "acme/app", "123.dkr.ecr.eu-west-1.amazonaws.com/acme/app"},
		{`"acme/app-${var.i}:1.2"`, `"prod"`, `""`, "image acme/app-${var.i}:1.2 1.2", "acme/app-${var.i}:1.2", "docker.io/acme/app-prod"},
		{`"${var.i}:26.1.0"`, `"node"`, `""`, "image node 26.1.0", "node", "docker.io/library/node"},
		{`"${var.i}:1.2"`, `"acme/app"`, `""`, "image ${var.i}:1.2 1.2", "${var.i}:1.2", "docker.io/acme/app"},
		{`"${var.i}:${var.unknown}"`, `"acme/app"`, `""`, "image ${var.i}:${var.unknown} ?", "${var.i}:${var.unknown}", "docker.io/acme/app"},
		{"var.i", `"acme/app:ghp_abc"`, `""`, "image var.i ?", "var.i", "docker.io/acme/app"},
		{"var.i", `"acme/app@sha256:` + strings.Repeat("a", 64) + `"`, `""`, "image var.i ?", "var.i", "docker.io/acme/app"},
		{"var.i", `"not an image"`, `""`, "", "", ""},
		{"var.i", `"a/` + strings.Repeat("b", 400) + `"`, `""`, "", "", ""},
		{`"acme/app-${var.unknown}:1.2"`, "", `""`, "", "", ""},
	} {
		f := files{"main.tf": "resource \"aws_lambda_function\" \"c\" {\n  image_uri = " + tc.image + "\n}", "v.tf": `variable "i" { default = ` + tc.defaults + ` }`}
		if tc.variables != "" {
			f["terraform.tfvars"] = "i = " + tc.variables
		}
		if tc.want == "" {
			wantComponents(t, f)
			wantWarnings(t, f, "unresolved main.tf:2 ~ var.")
			continue
		}
		wantWarnings(t, f)
		c := only(t, f)
		if show(c) != "main.tf:2 "+tc.want || c.Qualified != tc.qualified || c.Hidden != tc.hidden {
			t.Errorf("%+v: got %+v", tc, c)
		}
	}
}

func TestHiddenImageNameIsKeptInEveryPlaceOfAnImage(t *testing.T) {
	for place, want := range map[string]string{
		ecs("jsonencode([{ image = var.i }])"):                                            "var.i",
		ecs(`"[{\"image\": \"${var.i}\"}]"`):                                              "var.i",
		ecs("<<EOT\n[{\"image\": \"${var.i}\"}]\nEOT\n"):                                  "var.i",
		ecs(`templatefile("t.tpl", { v = var.i })`):                                       "a variable",
		"module \"x\" {\n  containers = { web = { image = var.i } }\n}":                   "var.i",
		"module \"x\" {\n  containers = var.containers\n}":                                "value in a variable file",
		"resource \"aws_lambda_function\" \"c\" {\n  image_uri = var.x ? var.i : null\n}": "var.x ? var.i : null",
	} {
		f := files{
			"main.tf": place, "t.tpl": `[{"image": "${v}"}]`,
			"terraform.tfvars": "i = \"acme/app:1.2\"\ncontainers = { web = { image = \"acme/app:1.2\" } }\n",
		}
		if strings.Contains(place, "containers = var") {
			f["terraform.tfvars"] = "containers = { web = { image = \"acme/app:1.2\" } }\n"
		} else {
			f["terraform.tfvars"] = "i = \"acme/app:1.2\"\n"
		}
		if c := only(t, f); c.Name != want || c.Qualified != want || c.Version != "1.2" || c.Hidden != "docker.io/acme/app" {
			t.Errorf("%s: got %+v", place, c)
		}
	}
}

func TestHiddenNamesOfOneExpressionAreAllKept(t *testing.T) {
	comps, _ := hcl.Extract(files{
		"main.tf":          ecs("jsonencode([for i in var.images : { image = i }])"),
		"terraform.tfvars": `images = ["a/one:1.2", "a/two:1.2"]`,
	}.repo())
	if len(comps) != 2 || comps[0].Hidden != "docker.io/a/one" || comps[1].Hidden != "docker.io/a/two" {
		t.Errorf("got %+v", comps)
	}
}

func TestEngineNameThatIsNotShownIsStillAComponent(t *testing.T) {
	f := files{"main.tf": "module \"cache\" {\n  engine = var.engine\n  engine_version = \"7.2\"\n}", "terraform.tfvars": `engine = "Valkey"`}
	if c := only(t, f); show(c) != "main.tf:3 platform var.engine 7.2" || c.Hidden != "Valkey" {
		t.Errorf("got %+v", c)
	}
	wantWarnings(t, f)
	f["terraform.tfvars"] = `engine = "not an engine"`
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved main.tf:2 ~ not shown")
}

func TestGatesThatComeThroughAReference(t *testing.T) {
	f := files{"main.tf": `locals {
  a = "kubelet --feature-gates=${var.gates},${var.one}=true,WinDSR=${var.on}"
}`, "terraform.tfvars": "gates = \"NodeSwap=true,KubeletTracing=false\"\none = \"Canary1x\"\non = \"true\"\n"}
	wantComponents(t, f, "main.tf:2 k8s-feature-gate KubeletTracing KubeletTracing=false", "main.tf:2 k8s-feature-gate NodeSwap NodeSwap=true",
		"main.tf:2 k8s-feature-gate WinDSR WinDSR=true", "main.tf:2 k8s-feature-gate var.gates, var.one, var.on var.gates, var.one, var.on=true")
	wantWarnings(t, f)
}

func TestHiddenGateNameIsKeptInEveryPlaceOfAGate(t *testing.T) {
	for place, want := range map[string]string{
		`locals { a = ["--feature-gates", "${var.g}=true"] }`:                                                                 "var.g=true",
		`locals { a = "kubelet --feature-gates=${var.g}=true" }`:                                                              "var.g=true",
		`locals { a = { featureGates = { (var.g) = true } } }`:                                                                "var.g=true",
		`locals { a = { featureGates = merge({ (var.g) = true }) } }`:                                                         "var.g=true",
		"resource \"helm_release\" \"c\" {\n  set {\n    name  = \"kubelet.featureGates.${var.g}\"\n    value = true\n  }\n}": "var.g=true",
		"resource \"aws_instance\" \"c\" {\n  user_data = templatefile(\"x.sh\", { v = var.g })\n}":                           "a variable=true",
	} {
		c := only(t, files{"main.tf": place, "x.sh": "kubelet --feature-gates=${v}=true\n", "terraform.tfvars": `g = "NodeSwap"`})
		if c.Raw != want || c.Name+"=true" != want || c.Hidden != "NodeSwap" {
			t.Errorf("%s: got %+v", place, c)
		}
	}
}

func TestParseErrorOfAVariableFileDoesNotQuoteIt(t *testing.T) {
	for name, content := range map[string]string{
		"a.tfvars": "x = \"" + canary + "\" " + canary + "\n", "b.tfvars": canary + "\n", "c.tfvars": "x = " + canary + "(\n", "d.tfvars": canary + " = 1\n" + canary + " = 2\n",
		"a.tfvars.json": `{"x": ` + canary + `}`, "b.tfvars.json": `{"` + canary + `": 1, "` + canary + `": 2, }`,
	} {
		_, warnings := hcl.Extract(files{"main.tf": "", name: content}.repo())
		if len(warnings) != 1 || strings.Contains(warnings[0].Message, canary) || strings.Contains(warnings[0].Message, "'C'") {
			t.Errorf("%s: %+v", name, warnings)
		}
	}
}

func TestComponentsOfARepositoryAreBounded(t *testing.T) {
	f := files{}
	for i := range 5 { // 1 000 clusters with 50 variable files each
		dir := "m" + strconv.Itoa(i) + "/"
		f[dir+"main.tf"] = strings.Repeat(cluster("var.v"), 1_000)
		f[dir+"terraform.tfvars"] = `v = "1.0"`
		for j := range 49 {
			f[dir+"v"+strconv.Itoa(j)+".tfvars"] = `v = "1.` + strconv.Itoa(j+1) + `"`
		}
	}
	comps, warnings := hcl.Extract(f.repo())
	if len(comps) != model.MaxComponents {
		t.Errorf("got %d components", len(comps))
	}
	if len(warnings) != 1 || warnings[0].Code != model.WarnTooLarge || warnings[0].File != "m4/main.tf" || !strings.Contains(warnings[0].Message, "200000") {
		t.Errorf("got %+v", warnings)
	}
}

func TestKeyFromAVariableFileDoesNotSelectWhatIsShown(t *testing.T) {
	const tables = `
locals {
  versions = { hunter2 = "1.31", other = "1.32", "1.36" = "1.30" }
  images   = { hunter2 = "node:26.1.0", other = "php:8.2" }
  apps     = { hunter2 = { image = "node:26.1.0" }, other = { image = "php:8.2" } }
}
`
	places := []string{
		cluster("local.versions[var.k]"), cluster(`"${local.versions["${var.k}"]}"`), cluster(`lookup(local.versions, var.k, "1.33")`),
		cluster(`var.k == "hunter2" ? "1.31" : "1.32"`), cluster(`merge(local.versions, { (var.k) = "1.29" })["hunter2"]`),
		cluster(`{ (var.k) = "1.31" }["hunter2"]`), cluster("local.versions[local.k]"),
		`resource "aws_lambda_function" "a" { image_uri = local.images[var.k] }`,
		`resource "aws_lambda_function" "a" { image_uri = "${local.images[var.k]}" }`,
		`module "a" { container_definitions = local.apps[var.k] }`,
		`module "a" { image = local.apps[var.k].image }`,
		`module "a" { inputs = { hunter2_image_name = "node", ("${var.k}_image_tag") = "26.1.0" } }`,
		"module \"a\" {\n  for_each = toset([var.k])\n  image = local.images[each.key]\n}",
		`module "a" { x = { cluster_version = local.versions[var.k] } }`,
		`module "a" { x = { (var.k) = { cluster_version = "1.31" }, hunter2 = { k8s_version = "1.32" } } }`,
		`module "a" { x = lookup({ (var.k) = { cluster_version = "1.31" } }, "hunter2", {}) }`,
		`resource "aws_lambda_function" "a" { image_uri = lookup({ (var.k) = "node:26.1.0" }, "hunter2", "php:8.2") }`,
		`locals { x = { featureGates = { "A1a" = local.versions[var.k] == "1.31" } } }`,
	}
	for _, place := range places {
		scan := func(key string) string {
			comps, warnings := hcl.Extract(files{"main.tf": place + tables + "locals { k = var.k }\n", "terraform.tfvars": `k = "` + key + `"`}.repo())
			for i := range comps { // Raw says the same, without the addresses of pointers
				comps[i].Spec = version.Unknown(comps[i].Spec.Reason())
			}
			return strings.Join(append(lines(comps), lines(warnings)...), "\n")
		}
		hit, miss := scan("hunter2"), scan("hunter3")
		if hit == "" || hit != miss {
			t.Errorf("%s: a right guess shows\n%s\na wrong one\n%s", place, hit, miss)
		}
	}
}

func TestKeyFromTheModuleOrWithTheFormOfAVersionSelectsAValue(t *testing.T) {
	f := files{"main.tf": cluster("var.versions[var.env]"), "v.tf": `variable "env" { default = "prod" }
variable "versions" { default = { prod = "1.31", "1" = "1.32" } }`}
	wantComponents(t, f, "main.tf:2 platform eks 1.31")
	f["env/a.tfvars"] = `env = "1"`
	wantComponents(t, f, "main.tf:2 platform eks 1.31", "main.tf:2 platform eks 1.32")
	f["env/a.tfvars"] = `env = "prod"`
	comps := wantComponents(t, f, "main.tf:2 platform eks ?", "main.tf:2 platform eks 1.31")
	if len(comps) == 2 && comps[0].Via != "key var.env comes from a variable file, not used (var-file env/a.tfvars)" {
		t.Errorf("via %q", comps[0].Via)
	}
}
