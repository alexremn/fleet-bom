// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

const taskJSON = "[\n  {\n    \"image\": \"node:26.1.0\"\n  }\n]\n"

func TestContainerDefinitionsAreReadFromAFile(t *testing.T) {
	for expr, where := range map[string]string{
		`file("task.json")`:                                "svc/app/task.json",
		`file("${path.module}/task.json")`:                 "svc/app/task.json",
		`file("./tasks/task.json")`:                        "svc/app/tasks/task.json",
		`file("../task.json")`:                             "svc/task.json",
		`templatefile("${path.module}/task.json", {})`:     "svc/app/task.json",
		`file("${path.module}/${local.name}.json")`:        "svc/app/task.json",
		`jsonencode(jsondecode(file("task.json")))`:        "svc/app/task.json",
		`local.definitions`:                                "svc/app/task.json",
		`var.x ? file("task.json") : file("../task.json")`: "svc/app/task.json",
	} {
		f := files{
			"svc/app/main.tf": ecs(expr) + "locals {\n  name = \"task\"\n  definitions = file(\"task.json\")\n}",
			where:             taskJSON,
		}
		comps, warnings := hcl.Extract(f.repo())
		if len(comps) != 1 || show(comps[0]) != where+":3 image node 26.1.0" {
			t.Errorf("%s: got %+v, %+v", expr, comps, warnings)
		}
	}
}

func TestTemplateFileTakesItsVariablesFromTheCall(t *testing.T) {
	f := files{
		"main.tf": ecs(`templatefile("task.tpl", {
    app_image = "node:${var.tag}"
    proxy     = local.proxy
    cpu       = var.cpu
  })`) + `variable "tag" { default = "26.1.0" }
locals { proxy = { name = "envoyproxy/envoy", tag = "v1.31.0" } }`,
		"task.tpl": `[
  { "image": "${app_image}", "cpu": ${cpu} },
  { "image": "${proxy.name}:${proxy.tag}" },
  { "image": "redis:${other}" }
]`,
		"prod.tfvars": `tag = "26.2.0"`,
	}
	comps := wantComponents(t, f, "task.tpl:2 image node 26.1.0", "task.tpl:2 image node 26.2.0",
		"task.tpl:3 image envoy v1.31.0", "task.tpl:4 image redis ?")
	if len(comps) > 0 && comps[0].Source != model.SourceTerraform {
		t.Errorf("source %q", comps[0].Source)
	}
	wantWarnings(t, f)
}

func TestGatesAreReadFromFiles(t *testing.T) {
	const script = "#!/bin/bash\nX=$${HOME}\nbootstrap.sh ${name} \\\n  --kubelet-extra-args '--feature-gates=NodeSwap=true'\n"
	wantComponents(t, files{
		"main.tf": `resource "aws_launch_template" "a" {
  user_data = base64encode(templatefile("${path.module}/user-data.sh", { name = "x" }))
}
resource "aws_instance" "b" {
  user_data = <<-EOT
    ${file("${path.module}/kubelet.yaml.txt")}
  EOT
}`,
		"user-data.sh":     script,
		"kubelet.yaml.txt": "featureGates:\n  WinDSR: true\n",
	}, "kubelet.yaml.txt:2 k8s-feature-gate WinDSR WinDSR=true", "user-data.sh:4 k8s-feature-gate NodeSwap NodeSwap=true")
}

func TestFileThatCannotBeReadIsANoteThatNamesIt(t *testing.T) {
	for expr, message := range map[string]string{
		`file("x.json")`: "svc/x.json",
		`templatefile("${path.module}/x.tpl", {})`:    "svc/x.tpl",
		`file("../../outside.json")`:                  "file() is not evaluated",
		`file("/etc/passwd")`:                         "file() is not evaluated",
		`file("${path.root}/x.json")`:                 "file() is not evaluated",
		`templatefile("${var.unknown}/x.json", null)`: "templatefile() is not evaluated",
	} {
		f := files{"svc/main.tf": ecs(expr), "etc/passwd": taskJSON, "outside.json": taskJSON}
		wantComponents(t, f)
		wantWarnings(t, f, "unresolved svc/main.tf:2 ~ "+message)
	}
	wantWarnings(t, files{"main.tf": "resource \"aws_instance\" \"a\" {\n  user_data = base64encode(file(\"x.sh\"))\n  policy = file(\"p.json\")\n}"},
		"unresolved main.tf:2 ~ x.sh")
}

func TestUnreadableTemplateIsReadAsPlainText(t *testing.T) {
	wantComponents(t, files{
		"main.tf": "resource \"x\" \"a\" {\n  user_data = templatefile(\"x.sh\", {})\n}",
		"x.sh":    "echo ${unclosed\nkubelet --feature-gates=NodeSwap=true\n",
	}, "x.sh:2 k8s-feature-gate NodeSwap NodeSwap=true")
}

func TestScriptsOfUserDataAreFoundThroughLocalsAndCloudInit(t *testing.T) {
	const flag = "kubelet --feature-gates="
	wantComponents(t, files{
		"main.tf": `locals {
  script = base64encode(templatefile("a.sh", { extra = file("b.sh") }))
}
resource "aws_launch_template" "a" {
  user_data = local.script
}
module "nodes" {
  source                  = "./nodes"
  pre_bootstrap_user_data = var.x ? file("c.sh") : null
}
data "cloudinit_config" "x" {
  part {
    content = file("d.sh")
  }
}
resource "x" "y" {
  policy = file("e.sh")
}`,
		"a.sh": flag + "A1a=true", "b.sh": flag + "B1b=true", "c.sh": flag + "C1c=true", "d.sh": flag + "D1d=true", "e.sh": flag + "E1e=true",
	}, "a.sh:1 k8s-feature-gate A1a A1a=true", "b.sh:1 k8s-feature-gate B1b B1b=true",
		"c.sh:1 k8s-feature-gate C1c C1c=true", "d.sh:1 k8s-feature-gate D1d D1d=true")
}

func TestFilesInsertedInARepositoryAreBounded(t *testing.T) {
	f := files{"big.json": `[{"image": "node:26.1.0"}, "` + strings.Repeat("x", 9<<20) + `"]`}
	for i := range 6 {
		f["m"+strconv.Itoa(i)+"/main.tf"] = ecs(`templatefile("../big.json", {})`)
	}
	comps, warnings := hcl.Extract(f.repo())
	if len(comps) != 1 || show(comps[0]) != "big.json:1 image node 26.1.0" {
		t.Errorf("got %+v", comps)
	}
	if !slices.ContainsFunc(warnings, func(w model.Warning) bool {
		return w.Code == model.WarnTooLarge && w.File == "m3/main.tf" && strings.Contains(w.Message, "32 MiB in this repository")
	}) {
		t.Errorf("got %+v", warnings)
	}
}

func TestPlainFileThatManyModulesInsertIsReadOnce(t *testing.T) {
	f := files{"big.json": `[{"image": "node:26.1.0"}, "` + strings.Repeat("x", 3<<20) + `"]`}
	for i := range 40 {
		f["m"+strconv.Itoa(i)+"/main.tf"] = ecs(`file("../big.json")`)
	}
	wantComponents(t, f, "big.json:1 image node 26.1.0")
	wantWarnings(t, f)
}

func TestOversizedModuleIsCutWithAWarning(t *testing.T) {
	comment := func(size int) string { return "/*" + strings.Repeat("x", size) + "*/\n" }
	f := files{
		"a/a.tf":               cluster(`"1.31"`) + comment(200_000),
		"a/b.tf":               comment(4<<20 - 100_000),
		"a/c.tf":               cluster(`"1.32"`),
		"b/a.tf":               cluster(`"1.33"`) + comment(4<<20),
		"c/a.tf":               cluster(`"1.34"`),
		"live/terragrunt.hcl":  comment(4 << 20),
		"live2/terragrunt.hcl": `inputs = { eks_version = "1.35" }`,
	}
	wantComponents(t, f, "a/a.tf:2 platform eks 1.31", "a/c.tf:2 platform eks 1.32", "c/a.tf:2 platform eks 1.34",
		"live2/terragrunt.hcl:1 platform eks 1.35")
	wantWarnings(t, f, `file-too-large a/b.tf:0 ~ more than 4 MiB of HCL in directory "a"`,
		`file-too-large b/a.tf:0 ~ more than 4 MiB of HCL in directory "b"`,
		`file-too-large live/terragrunt.hcl:0 ~ more than 4 MiB of HCL in directory "live"`)
}

func TestJSONVariableFiles(t *testing.T) {
	f := files{
		"main.tf":                     cluster("var.v") + "module \"x\" {\n  a = var.web\n}",
		"variables.tf":                `variable "v" { default = "1.30" }`,
		"terraform.tfvars":            `v = "1.31"`,
		"terraform.tfvars.json":       `{"v": 1.32}`,
		"env/prod.tfvars.json":        "{\n  \"v\": \"1.33\",\n  \"web\": {\"list\": [\n    {\"image\": \"node:26.1.0\"}]},\n  \"args\": \"--feature-gates=NodeSwap=true\"\n}",
		"env/terraform.tfvars.json":   `{"v": "1.34"}`,
		"env/x/unicode.tfvars.json":   `{"v": "1.3\u0035", "n": null, "b": true}`,
		"env/x/bad.tfvars.json":       "{\n\"v\": }",
		"env/x/deep.auto.tfvars.json": strings.Repeat("[", 100_000),
	}
	comps := wantComponents(t, f,
		"env/prod.tfvars.json:4 image node 26.1.0", "env/prod.tfvars.json:5 k8s-feature-gate NodeSwap NodeSwap=true",
		"main.tf:2 platform eks 1.32", "main.tf:2 platform eks 1.33", "main.tf:2 platform eks 1.34", "main.tf:2 platform eks 1.35")
	if len(comps) == 6 && comps[3].Via != "var.v (var-file env/prod.tfvars.json)" {
		t.Errorf("via %q", comps[3].Via)
	}
	wantWarnings(t, f, "parse-error env/x/bad.tfvars.json:2", "parse-error env/x/deep.auto.tfvars.json:1")
	f["z.auto.tfvars.json"] = `{"v": "1.29"}`
	f["y.auto.tfvars"] = `v = "1.28"`
	wantComponents(t, files{"main.tf": f["main.tf"], "z.auto.tfvars.json": f["z.auto.tfvars.json"], "y.auto.tfvars": f["y.auto.tfvars"]},
		"main.tf:2 platform eks 1.29")
}

func TestTofuFilesBelongToTheModule(t *testing.T) {
	wantComponents(t, files{"a/main.tofu": cluster("var.v"), "a/vars.tf": `variable "v" { default = "1.31" }`, "a/env/p.tfvars": `v = "1.30"`},
		"a/main.tofu:2 platform eks 1.30", "a/main.tofu:2 platform eks 1.31")
}

func TestTemplateThatInsertsItselfEnds(t *testing.T) {
	f := files{
		"main.tf": "resource \"x\" \"a\" {\n  user_data = templatefile(\"t.tpl\", {})\n}",
		"t.tpl":   strings.Repeat("${templatefile(\"t.tpl\", {})}\n", 10),
	}
	_, warnings := hcl.Extract(f.repo())
	if len(warnings) == 0 || warnings[0].Code != model.WarnParse {
		t.Errorf("got %+v", warnings)
	}
}

func TestTemplateBeyondTheModuleLimitIsReadAsPlainTextWithAWarning(t *testing.T) {
	f := files{
		"a/main.tf": "resource \"x\" \"a\" {\n  user_data = templatefile(\"x.sh\", { v = \"true\" })\n}",
		"a/z.tf":    "/*" + strings.Repeat("x", 4<<20-1000) + "*/\n",
		"a/x.sh":    "kubelet --feature-gates=NodeSwap=${v}\n" + strings.Repeat("x", 2000),
	}
	comps, warnings := hcl.Extract(f.repo())
	if len(comps) != 1 || show(comps[0]) != "a/x.sh:1 k8s-feature-gate NodeSwap NodeSwap" {
		t.Errorf("got %+v", comps)
	}
	if len(warnings) != 1 || warnings[0].Code != model.WarnTooLarge || warnings[0].File != "a/main.tf" || !strings.Contains(warnings[0].Message, `directory "a"`) {
		t.Errorf("got %+v", warnings)
	}
}

func TestLiteralAfterALoopOfATemplateIsReportedAtItsOwnLine(t *testing.T) {
	const loop = "[\n%{ for i in images ~}\n  {\"image\": \"${i}\"},\n%{ endfor ~}\n  {\"image\": \"node:26.3.8\"}\n%{ if x ~}\n  ,{\"image\": \"redis:7\"}\n%{ endif ~}\n]\n"
	comps := wantComponents(t, files{
		"main.tf":         ecs(`templatefile("loop.tpl", { images = ["node:26.3.9"], x = var.x })`),
		"loop.tpl":        loop,
		"heredoc/main.tf": ecs("<<EOT\n" + loop + "EOT\n"),
	}, "heredoc/main.tf:7 image node 26.3.8", "heredoc/main.tf:9 image redis 7", "loop.tpl:5 image node 26.3.8", "loop.tpl:7 image redis 7")
	if len(comps) == 4 && comps[2].Via != "" {
		t.Errorf("via %q", comps[2].Via)
	}
}

func TestLiteralAfterAnInterpolationOfSeveralLinesIsReportedAtItsOwnLine(t *testing.T) {
	wantComponents(t, files{"main.tf": ecs("<<EOT\n[${join(\",\",\n  var.more)\n}, {\"image\": \"node:26.3.8\"},\n{\"image\": \"redis:${\n  var.tag\n}\"}]\nEOT\n")},
		"main.tf:5 image node 26.3.8", "main.tf:6 image redis ?")
}

func TestIgnoredFileGivesANoteAndNoComponent(t *testing.T) {
	f := files{"main.tf": ecs(`file("ignored/task.json")`) + "resource \"aws_instance\" \"a\" {\n  user_data = templatefile(\"ignored/x.sh\", {})\n}"}
	repo := f.repo()
	read := repo.Read
	repo.Read = func(name string) ([]byte, error) {
		if strings.HasPrefix(name, "ignored/") {
			return nil, fmt.Errorf("%s: %w", name, model.ErrIgnored)
		}
		return read(name)
	}
	comps, warnings := hcl.Extract(repo)
	if len(comps) != 0 || len(warnings) != 2 || warnings[0].Code != model.NoteUnresolved || warnings[1].Code != model.NoteUnresolved ||
		!strings.Contains(warnings[0].Message, "ignored/task.json") || !strings.Contains(warnings[1].Message, "ignored/x.sh") {
		t.Errorf("got %+v, %+v", comps, warnings)
	}
}
