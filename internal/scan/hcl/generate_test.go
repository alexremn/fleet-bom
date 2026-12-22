// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

const versionsCode = `terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}
provider "datadog" {
  version = "2.1.0"
}
`

// generate returns a Terragrunt file whose generated code starts on line 4.
func generate(path, code string) string {
	return "generate \"x\" {\n  path     = \"" + path + "\"\n  contents = <<EOF\n" + code + "EOF\n}\n"
}

func TestGeneratedTerraformCodeIsRead(t *testing.T) {
	const heredoc = "<<EOF\n" + versionsCode + "EOF\n"
	for name, content := range map[string]string{
		"block":     generate("versions.tf", versionsCode),
		"tofu":      generate("versions.TOFU", versionsCode),
		"indented":  strings.ReplaceAll(generate("x.tf", "    "+strings.ReplaceAll(versionsCode, "\n", "\n    ")), "<<EOF", "<<-EOF"),
		"attribute": "generate = { x = {\n  path     = \"x.tf\"\n  contents = " + heredoc + "} }\n",
		"merge":     "generate = merge(local.g, {})\nlocals {\n  g = { x = { path = \"x.tf\", contents = " + heredoc + "} }\n}\n",
		"local":     "locals {\n  code = \"x\"\n  versions = " + heredoc + "}\ngenerate \"x\" {\n  path = \"x.tf\"\n  contents = local.versions\n}\n",
		"inserted":  "locals {\n  code = \"x\"\n  versions = " + heredoc + "}\n" + generate("x.tf", "# head\n${local.versions}\n"),
	} {
		for _, path := range []string{"live/terragrunt.hcl", "root.hcl", "_envcommon/versions.hcl"} {
			f := files{path: content}
			comps := wantComponents(t, f, path+":8 terraform-provider hashicorp/aws ~> 5.0", path+":13 terraform-provider hashicorp/datadog 2.1.0")
			if len(comps) != 2 || comps[0].Raw != "~> 5.0" {
				t.Errorf("%s: got %+v", name, comps)
			}
			wantWarnings(t, f)
		}
	}
}

func TestEverythingInGeneratedCodeIsRead(t *testing.T) {
	f := files{"live/terragrunt.hcl": generate("main.tf", `resource "aws_eks_cluster" "a" {
  version = "1.28"
}
module "eks" {
  eks_managed_node_groups = { a = { cluster_version = "1.29" } }
  runtime = "nodejs26.x"
  image   = "node:26.1.0"
}
resource "aws_rds_cluster" "a" {
  engine         = "mysql"
  engine_version = var.mysql
}
variable "mysql" { default = "8.0" }
resource "helm_release" "a" {
  chart   = "redis"
  version = "17.0.0"
}
resource "aws_instance" "a" {
  user_data = <<EOT
kubelet --feature-gates=NodeSwap=true,WinDSR=$${local.on}
EOT
}
locals { on = "false" }
resource "aws_ecs_task_definition" "a" {
  container_definitions = file("task.json")
}
`), "live/task.json": taskJSON}
	comps := wantComponents(t, f, "live/task.json:3 image node 26.1.0",
		"live/terragrunt.hcl:5 platform eks 1.28", "live/terragrunt.hcl:8 platform eks 1.29",
		"live/terragrunt.hcl:9 runtime node 26", "live/terragrunt.hcl:10 image node 26.1.0",
		"live/terragrunt.hcl:14 platform mysql 8.0", "live/terragrunt.hcl:19 helm-chart redis 17.0.0",
		"live/terragrunt.hcl:23 k8s-feature-gate NodeSwap NodeSwap=true", "live/terragrunt.hcl:23 k8s-feature-gate WinDSR WinDSR=false")
	for _, c := range comps {
		if c.Source != model.SourceTerragrunt {
			t.Errorf("source %q of %s", c.Source, show(c))
		}
	}
}

func TestInterpolationInGeneratedCode(t *testing.T) {
	const locals = "locals {\n  v = \"5.80\"\n  name = \"aws\"\n  n = 3\n  constraint = \"~> 4.0\"\n  extra = \"  random = \\\"~> 3.0\\\"\"\n}\n"
	for _, tc := range []struct{ entry, want, raw string }{
		{`aws = { version = "${local.v}" }`, "hashicorp/aws 5.80", `"${local.v}"`},
		{`aws = { version = "~> ${local.v}" }`, "hashicorp/aws ~> 5.80", "~> ${local.v}"},
		{`aws = "${local.constraint}"`, "hashicorp/aws ~> 4.0", `"${local.constraint}"`},
		{`aws = { version = ${local.v} }`, "hashicorp/aws 5.80", "${local.v}"},
		{`aws = { version = "~> 5.${local.n}" }`, "hashicorp/aws ~> 5.3", "~> 5.${local.n}"},
		{`aws = { version = "${include.root.locals.v}" }`, "hashicorp/aws ?", `"${include.root.locals.v}"`},
		{`aws = { version = "~> ${get_env("V", "5.0")}" }`, "hashicorp/aws ~> ??", `~> ${get_env("V", "5.0")}`},
		{`aws = { version = ${dependency.x.outputs.v} }`, "hashicorp/aws ?", "${dependency.x.outputs.v}"},
		{`aws = { source = "hashicorp/aws", version = "5.1", x = [${jsonencode(local.v)}] } # ${local.no}`, "hashicorp/aws 5.1", "5.1"},
		{`${local.name} = { source = "acme/aws", version = "5.1" }`, "acme/aws 5.1", "5.1"},
		{`${local.no} = { source = "acme/aws", version = "5.1" }`, "acme/aws 5.1", "5.1"},
	} {
		f := files{"terragrunt.hcl": generate("x.tf", "terraform {\n required_providers {\n"+tc.entry+"\n}\n}\n") + locals}
		wantWarnings(t, f)
		if c := only(t, f); show(c) != "terragrunt.hcl:6 terraform-provider "+tc.want || c.Raw != tc.raw {
			t.Errorf("%s: got %s, raw %q", tc.entry, show(c), c.Raw)
		}
	}
	// a whole line is reported where it is written
	f := files{"terragrunt.hcl": generate("x.tf", "terraform {\n required_providers {\n${local.extra}\n}\n}\n") + locals}
	wantComponents(t, f, "terragrunt.hcl:16 terraform-provider hashicorp/random ~> 3.0")
	wantWarnings(t, f)
}

func TestReasonOfAnUnknownInterpolationNamesIt(t *testing.T) {
	c := only(t, files{"terragrunt.hcl": generate("x.tf", "provider \"aws\" {\n  version = \"${include.root.locals.v}\"\n}\n")})
	if c.Via != "include.root.locals.v is not known statically" || c.Spec.Known() {
		t.Errorf("got %+v", c)
	}
}

func TestProviderNamedByAnInterpolation(t *testing.T) {
	const locals = "locals {\n  name = \"datadog\"\n  source = \"DataDog/datadog\"\n}\n"
	for code, want := range map[string]string{
		"provider \"${local.name}\" {\n  version = \"2.1\"\n}\n":                                                "${local.name}|hashicorp/datadog",
		"terraform {\n required_providers {\n ${local.name} = \"2.1\"\n }\n}\n":                                 "${local.name}|hashicorp/datadog",
		"terraform {\n required_providers {\n x = { source = \"${local.source}\", version = \"2.1\" }\n }\n}\n": "${local.source}|datadog/datadog",
	} {
		f := files{"terragrunt.hcl": generate("x.tf", code) + locals}
		if c := only(t, f); c.Name+"|"+c.Hidden != want || c.Version != "2.1" {
			t.Errorf("%s: got %+v", code, c)
		}
		wantWarnings(t, f)
	}
	for _, code := range []string{
		"\nprovider \"${local.no}\" {\n  version = \"2.1\"\n}\n",
		"terraform {\n required_providers {\n ${local.no} = \"2.1\"\n }\n}\n",
		"terraform {\n required_providers {\n x = { source = \"${local.no}\", version = \"2.1\" }\n }\n}\n",
	} {
		f := files{"terragrunt.hcl": generate("x.tf", code)}
		wantComponents(t, f)
		wantWarnings(t, f, "unresolved terragrunt.hcl:6 ~ provider not resolved statically")
	}
}

func TestEscapedInterpolationBelongsToTheGeneratedCode(t *testing.T) {
	f := files{"terragrunt.hcl": "locals { v = \"9.9\" }\n" + generate("x.tf", `variable "v" { default = "5.80" }
provider "aws" {
  version = "$${var.v}"
}
provider "random" {
  version = local.v
}
provider "null" {
  version = "$${local.v}"
}
`)}
	comps := wantComponents(t, f, "terragrunt.hcl:7 terraform-provider hashicorp/aws 5.80",
		"terragrunt.hcl:10 terraform-provider hashicorp/random ?", "terragrunt.hcl:13 terraform-provider hashicorp/null ?")
	if len(comps) == 3 && comps[1].Via != "local.v is not declared here" {
		t.Errorf("via %q", comps[1].Via)
	}
}

func TestOneGeneratedFileUsesWhatAnotherDeclares(t *testing.T) {
	f := files{"terragrunt.hcl": generate("a.tf", "provider \"datadog\" {\n  version = var.v\n}\n") +
		generate("b.tf", "variable \"v\" { default = \"2.1\" }\nterraform {\n  required_providers {\n    datadog = { source = \"DataDog/datadog\" }\n  }\n}\n")}
	wantComponents(t, f, "terragrunt.hcl:5 terraform-provider datadog/datadog 2.1", "terragrunt.hcl:15 terraform-provider datadog/datadog ?")
	wantWarnings(t, f)
}

func TestOnlyTerraformCodeIsReadFromGeneratedFiles(t *testing.T) {
	for path, isRead := range map[string]bool{
		"x.tf": true, "dir/x.tofu": true, "${local.name}.tf": true, "${local.name}": true, "x.${local.ext}": true,
		"x.tfvars": false, "x.tf.json": false, ".terraform-version": false, "${local.name}.json": false, "x": false, "x.tf.tpl": false,
	} {
		f := files{"terragrunt.hcl": generate(path, versionsCode)}
		var want []string
		if isRead {
			want = []string{"terragrunt.hcl:8 terraform-provider hashicorp/aws ~> 5.0", "terragrunt.hcl:13 terraform-provider hashicorp/datadog 2.1.0"}
		}
		wantComponents(t, f, want...)
		wantWarnings(t, f)
	}
}

func TestGeneratedCodeThatCannotBeReadIsANote(t *testing.T) {
	const head = "generate \"x\" {\n  path = \"x.tf\"\n  contents = "
	for content, want := range map[string]string{
		head + "file(\"x.tf\")\n}":                                          "3 ~ file() is not evaluated",
		head + "templatefile(\"x.tpl\", {})\n}":                             "3 ~ templatefile() is not evaluated",
		head + "local.no\n}":                                                "3 ~ local.no is not declared here",
		head + "\"${include.root.locals.code}\"\n}":                         "3 ~ include.root.locals.code is not known statically",
		"generate = local.no":                                               "1 ~ local.no is not declared here",
		"generate = {\n  x = local.no\n}":                                   "2 ~ local.no is not declared here",
		"generate = read_terragrunt_config(\"x.hcl\").generate":             "1 ~ read_terragrunt_config() is not evaluated",
		generate("x.tf", "\nthis is = = not Terraform\n"):                   "5 ~ not readable as Terraform code",
		generate("x.tf", "# a\n${include.root.locals.code}\n# b\n"):         "5 ~ include.root.locals.code is not known statically",
		generate("x.tf", "terraform {\n  x = ${local.no} ${local.no}\n}\n"): "5 ~ not readable as Terraform code",
	} {
		f := files{"terragrunt.hcl": content, "x.tf": "", "x.tpl": versionsCode}
		wantComponents(t, f)
		wantWarnings(t, f, "unresolved terragrunt.hcl:"+want)
	}
}

func TestUnknownPartOfGeneratedCodeDoesNotHideTheRest(t *testing.T) {
	f := files{"terragrunt.hcl": generate("x.tf", "${include.root.locals.header}\n"+versionsCode+"  ${file(\"more.tf\")}\n")}
	wantComponents(t, f, "terragrunt.hcl:9 terraform-provider hashicorp/aws ~> 5.0", "terragrunt.hcl:14 terraform-provider hashicorp/datadog 2.1.0")
	wantWarnings(t, f, "unresolved terragrunt.hcl:4 ~ include.root.locals.header", "unresolved terragrunt.hcl:16 ~ file() is not evaluated")
}

func TestBothSidesOfADirectiveInGeneratedCodeAreRead(t *testing.T) {
	f := files{"terragrunt.hcl": generate("x.tf", `%{ if local.new ~}
provider "aws" {
  version = "~> 5.0"
}
%{ else ~}
provider "aws" {
  version = "~> 4.0"
}
%{ endif ~}
%{ for name in local.names ~}
module "eks" {
  cluster_version = "1.28"
}
%{ endfor ~}
provider "random" {
  version = "%{ if local.new }3.1%{ else }3.0%{ endif }"
}
`)}
	wantComponents(t, f, "terragrunt.hcl:6 terraform-provider hashicorp/aws ~> 5.0", "terragrunt.hcl:10 terraform-provider hashicorp/aws ~> 4.0",
		"terragrunt.hcl:15 platform eks 1.28", "terragrunt.hcl:19 terraform-provider hashicorp/random ?")
	wantWarnings(t, f)
}

func TestContentsWithAlternativesAreAllRead(t *testing.T) {
	f := files{"terragrunt.hcl": `generate "x" {
  path     = "x.tf"
  contents = local.new ? local.a : <<EOF
provider "aws" { version = "4.0" }
EOF
}
locals { a = "provider \"aws\" {\n version = \"5.0\"\n}\n" }`}
	wantComponents(t, f, "terragrunt.hcl:4 terraform-provider hashicorp/aws 4.0", "terragrunt.hcl:7 terraform-provider hashicorp/aws 5.0")
	wantWarnings(t, f)
}

func TestGenerateInOtherFilesIsNotCode(t *testing.T) {
	f := files{
		"main.tf":          generate("x.tf", versionsCode),
		"a/terragrunt.hcl": "generate \"x\" { path = \"x.tf\" }\ngenerate \"y\" {\n  path = \"y.tf\"\n  contents = \"\"\n}",
		"b/terragrunt.hcl": "generate = null",
		"c/terragrunt.hcl": "remote_state {\n  generate = {\n    path = \"backend.tf\"\n    if_exists = \"skip\"\n  }\n}",
	}
	wantComponents(t, f)
	wantWarnings(t, f)
}

func TestValueInsertedInGeneratedCodeIsNotShownUnlessItIsAVersion(t *testing.T) {
	codes := []string{
		"  ${local.s}", "x = ${local.s}", "provider \"${local.s}\" {\n  version = \"1.0\"\n}",
		"terraform {\n  required_providers {\n    ${local.s} = \"1.0\"\n    ${local.s} = { source = \"${local.s}\" }\n  }\n}",
	}
	values := []string{
		`"${local.s}"`, `"x-${local.s}"`, `"26-${local.s}"`, `"node:${local.s}"`, `${local.s}`, `x${local.s}`, "<<EOT\n${local.s}\nEOT\n",
		`"$${local.copy}"`, `local.copy`, `"[{\"image\": \"node:${local.s}\"}]"`, `{ ${local.s} = true }`, `"--feature-gates=${local.s}"`,
		`{ image = "${local.s}" }`, `"${local.s}-${local.no}"`, `lookup({ a = "${local.s}" }, "a", "1")`,
	}
	for _, place := range places {
		if !strings.HasPrefix(place, "inputs") {
			for _, value := range values {
				codes = append(codes, strings.Replace(place, "%s", value, 1))
			}
		}
	}
	for _, secret := range secrets {
		for _, code := range codes {
			content := generate("x.tf", code+"\nlocals {\n copy = \"${local.s}\"\n}\n") + "locals { s = \"" + secret + "\" }"
			comps, warnings := hcl.Extract(files{"terragrunt.hcl": content}.repo())
			for _, shown := range append(lines(comps), lines(warnings)...) {
				lower := strings.ToLower(shown)
				isImageName := strings.Contains(shown, "Kind:image") && strings.ToLower(secret) == secret
				if !isImageName && (strings.Contains(lower, "canary") || strings.Contains(lower, "1234567890") || strings.Contains(lower, "4.4.4")) {
					t.Errorf("%s in %s: shown in %s", secret, code, shown)
				}
				if strings.Contains(shown, "x0") || strings.Contains(shown, "x1_") {
					t.Errorf("%s: placeholder in %q", code, shown)
				}
			}
		}
	}
}

func TestLimitsOfGeneratedCode(t *testing.T) {
	var doubling strings.Builder
	doubling.WriteString("locals {\n  a0 = \"# x\\n\"\n")
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&doubling, "  a%d = \"${local.a%[2]d}\\n${local.a%[2]d}\\n\"\n", i, i-1)
	}
	doubling.WriteString("  loop = \"\\n${local.loop}\\n\"\n}\n")
	for name, tc := range map[string]struct{ content, code string }{
		"nested":   {generate("x.tf", "a = "+strings.Repeat("[", 5000)+strings.Repeat("]", 5000)+"\n"), "parse-error"},
		"doubling": {generate("x.tf", "${local.a50}\n") + doubling.String(), "file-too-large"},
		"loop":     {generate("x.tf", "${local.loop}\n") + doubling.String(), "file-too-large"},
		"large":    {generate("x.tf", "/*"+strings.Repeat("x", 3<<20)+"*/\n"), "file-too-large"},
	} {
		_, warnings := hcl.Extract(files{"terragrunt.hcl": tc.content}.repo())
		if len(warnings) == 0 || fmt.Sprint(warnings[0].Code) != tc.code || warnings[0].File != "terragrunt.hcl" {
			t.Errorf("%s: got %+v", name, warnings)
		}
	}
}

func TestManyInterpolationsInGeneratedCode(t *testing.T) {
	const block = "a \"b\" {\n  c = \"${local.v}${local.v}\"\n  d = ${local.v}\n}\n"
	f := files{"terragrunt.hcl": generate("x.tf", strings.Repeat(block, 2_500)+"provider \"aws\" { version = \"${local.v}\" }\n") + "locals { v = \"5.0\" }"}
	wantComponents(t, f, "terragrunt.hcl:10004 terraform-provider hashicorp/aws 5.0")
	wantWarnings(t, f)
}

func TestEveryBranchOfGeneratedCodeIsRead(t *testing.T) {
	provider := func(v string) string { return "provider \"aws\" {\n  version = \"" + v + "\"\n}\n" }
	f := files{"terragrunt.hcl": generate("x.tf",
		"%{ if a ~}\n"+provider("1.0")+"%{ else ~}\n%{ if b ~}\n"+provider("2.0")+"%{ else ~}\n"+provider("3.0")+"%{ endif ~}\n%{ endif ~}\n"+
			"%{ if c ~}\n%{ if d ~}\n"+provider("4.0")+"%{ else ~}\n"+provider("5.0")+"%{ endif ~}\n%{ endif ~}\n")}
	comps, warnings := hcl.Extract(f.repo())
	var got []string
	for _, c := range comps {
		got = append(got, c.Version)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"1.0", "2.0", "3.0", "4.0", "5.0"}) || len(warnings) != 0 {
		t.Errorf("got %q, %+v", got, warnings)
	}
}

func TestTooManyBranchesOfGeneratedCodeAreMentioned(t *testing.T) {
	const n = 60
	code := strings.Repeat("%{ if a ~}\nprovider \"aws\" {\n  version = \"1.0\"\n}\n%{ else ~}\n", n) + strings.Repeat("%{ endif ~}\n", n)
	_, warnings := hcl.Extract(files{"terragrunt.hcl": generate("x.tf", code)}.repo())
	if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "generated code not read completely") {
		t.Errorf("got %+v", warnings)
	}
}

func TestSeveralLabelsWithInsertionsAreRead(t *testing.T) {
	f := files{"terragrunt.hcl": generate("x.tf", "resource \"aws_iam_role_${local.a}\" \"b_${local.a}\" {}\n"+cluster(`"1.28"`)+"\n") + "locals { a = \"x\" }"}
	comps, warnings := hcl.Extract(f.repo())
	if len(comps) != 1 || comps[0].Version != "1.28" || len(warnings) != 0 {
		t.Errorf("got %+v, %+v", comps, warnings)
	}
}
