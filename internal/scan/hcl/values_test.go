// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

func TestVariableDefaultComesFromAnotherFileOfTheDirectory(t *testing.T) {
	c := only(t, files{
		"eks/main.tf":      cluster("var.cluster_version"),
		"eks/variables.tf": `variable "cluster_version" { default = "1.31" }`,
		"other/main.tf":    `variable "cluster_version" { default = "1.36" }`,
	})
	if show(c) != "eks/main.tf:2 platform eks 1.31" || c.Via != "var.cluster_version" || c.Raw != "var.cluster_version" {
		t.Errorf("got %+v", c)
	}
	if c.Source != model.SourceTerraform {
		t.Errorf("source %q", c.Source)
	}
}

func TestLocalsResolveInAnyOrderAndThroughEachOther(t *testing.T) {
	c := only(t, files{"main.tf": cluster("local.k8s") + `
locals {
  k8s   = "${local.major}.${local.sizes.minor[1]}"
  major = var.major
}
locals { sizes = { minor = ["30", local.last] } }
locals { last = 33 }
variable "major" { default = 1 }
`})
	if show(c) != "main.tf:2 platform eks 1.33" || c.Via != "local.k8s" {
		t.Errorf("got %+v", c)
	}
}

func TestOneUnresolvedPartOfALocalDoesNotHideTheOthers(t *testing.T) {
	wantComponents(t, files{"main.tf": cluster("local.eks.version") + `
locals {
  eks = {
    subnets = data.aws_subnets.all.ids
    version = "1.31"
  }
}`}, "main.tf:2 platform eks 1.31")
}

func TestVersionWrittenAsANumberKeepsItsZero(t *testing.T) {
	wantComponents(t, files{"main.tf": cluster("1.30")}, "main.tf:2 platform eks 1.30")
}

func TestAutomaticVariableFilesOverrideDefaults(t *testing.T) {
	f := files{
		"main.tf":          cluster("var.v"),
		"variables.tf":     `variable "v" { default = "1.31" }`,
		"terraform.tfvars": `v = "1.32"`,
	}
	wantComponents(t, f, "main.tf:2 platform eks 1.32")
	f["b.auto.tfvars"] = `v = "1.34"`
	f["a.auto.tfvars"] = `v = "1.33"`
	wantComponents(t, f, "main.tf:2 platform eks 1.34")
}

func TestEveryOtherVariableFileAddsAVariableSet(t *testing.T) {
	comps := wantComponents(t, files{
		"main.tf":        cluster("var.v"),
		"variables.tf":   `variable "v" { default = "1.36" }`,
		"prod.tfvars":    `v = "1.31"`,
		"same.tfvars":    `v = "1.36"`,
		"staging.tfvars": `unrelated = true`,
	}, "main.tf:2 platform eks 1.31", "main.tf:2 platform eks 1.36")
	if comps[0].Via != "var.v (var-file prod.tfvars)" || comps[1].Via != "var.v" {
		t.Errorf("via %q and %q", comps[0].Via, comps[1].Via)
	}
}

func TestVariableWithoutDefaultIsAnUnknownVersionThatNamesIt(t *testing.T) {
	for name, content := range map[string]string{
		"direct":        cluster("var.v") + `variable "v" {}`,
		"not declared":  cluster("var.v"),
		"through local": cluster("local.x") + `locals { x = var.v }`,
		"in a template": cluster(`"1.${var.v}"`),
	} {
		c := only(t, files{"main.tf": content})
		if c.Spec.Known() || c.Via != "var.v has no default" || c.Line != 2 {
			t.Errorf("%s: got %+v", name, c)
		}
	}
}

func TestNullDefaultIsAnUnknownVersion(t *testing.T) {
	c := only(t, files{"main.tf": cluster("var.v") + "variable \"v\" {\n  default = null\n}"})
	if c.Spec.Known() || c.Version != "" || c.Via != "var.v is null" {
		t.Errorf("got %+v", c)
	}
}

func TestComputedVersionsAreUnknownAndNeverVanish(t *testing.T) {
	for _, expr := range []string{
		`var.x ? "1.31" : "1.33"`, `(var.x ? "1.31" : "1.33")`, `"${var.x ? "1.31" : "1.33"}"`,
		`coalesce(var.v, "1.31")`, `try(var.v, "1.31")`, `lookup(local.m, "a", "1.31")`, `tostring(1.31)`,
		`local.m[var.env]`, `local.m["absent"]`, `local.m.absent`, `local.list[9]`, `local.list[0].x`, `local.absent`,
		`each.value.version`, `count.index`, `local.loop`, `one(module.x.v)`, `dependency.eks.outputs.version`, `local.either.v`,
		`[for v in ["1.31"] : v][0]`, `var.xs[*].version`, `1 + 1`, `-1`, `!true`, `""`, `"latest"`,
		`merge({ v = "1.31" }, var.more).v`, `"%{ if var.x }1.31%{ else }1.33%{ endif }"`, `{ a = 1 }`, `["1.31"]`,
	} {
		comps, _ := hcl.Extract(files{"main.tf": `
variable "x" { default = true }
locals {
  m      = { a = "1.36", b = "1.31" }
  list   = ["1.36"]
  loop   = local.loop
  either = var.x ? { v = "1.36" } : { v = "1.31" }
}
` + cluster(expr)}.repo())
		if len(comps) != 1 || comps[0].Spec.Known() || comps[0].Name != "eks" || comps[0].Line != 10 {
			t.Errorf("%s: got %+v", expr, comps)
			continue
		}
		checkInvariants(t, comps[0])
	}
}

func TestMapsOfVersionsResolveByKnownKey(t *testing.T) {
	const locals = `
locals {
  env  = "prod"
  base = { dev = "1.36" }
  v    = merge(var.more, local.base, { "prod" = "1.31", (local.other) = "1.33" })
  other = "stage"
}`
	for expr, want := range map[string]string{
		`local.v["prod"]`: "1.31", `local.v[local.env]`: "1.31", `local.v.dev`: "1.36", `local.v["stage"]`: "1.33",
		`{ a = "1.32" }.a`: "1.32", `"${local.v.dev}"`: "1.36", `(local.v).prod`: "1.31",
	} {
		wantComponents(t, files{"main.tf": cluster(expr) + locals}, "main.tf:2 platform eks "+want)
	}
}

func TestRawIsTheSourceTextCutTo200Bytes(t *testing.T) {
	long := `"` + strings.Repeat("é", 150) + `${var.x}"`
	c := only(t, files{"main.tf": cluster(long)})
	if c.Raw != strings.Repeat("é", 100) {
		t.Errorf("raw %q", c.Raw)
	}
	c = only(t, files{"main.tf": cluster("(var.x ?\n    \"1.31\" :\n    \"" + model.Unknown + "\")")})
	if c.Raw != `(var.x ? "1.31" : "?")` {
		t.Errorf("raw %q", c.Raw)
	}
}

func TestOverrideFileWinsOverTheVariableDefault(t *testing.T) {
	wantComponents(t, files{
		"override.tf":  `variable "v" { default = "1.31" }`,
		"main.tf":      cluster("var.v"),
		"variables.tf": `variable "v" { default = "1.36" }`,
	}, "main.tf:2 platform eks 1.31")
}

func TestHclFileUsesOnlyItsOwnLocals(t *testing.T) {
	wantComponents(t, files{
		"eks/a.tf":           `locals { v = "1.36" }`,
		"eks/other.hcl":      `locals { v = "1.35" }`,
		"eks/terragrunt.hcl": "inputs = {\n  cluster_version = local.v\n}",
	}, "eks/terragrunt.hcl:2 platform eks ?")
}

func TestHostileInputEndsWithAWarning(t *testing.T) {
	const n = 50_000
	for name, content := range map[string]string{
		"brackets":     "a = " + strings.Repeat("[", n),
		"closed":       "a = " + strings.Repeat("[", n) + strings.Repeat("]", n),
		"parentheses":  "a = " + strings.Repeat("(", n) + "1" + strings.Repeat(")", n),
		"blocks":       strings.Repeat("a {\n", n) + strings.Repeat("}\n", n),
		"templates":    "a = " + strings.Repeat(`"${`, n) + "1" + strings.Repeat(`}"`, n),
		"negation":     "a = " + strings.Repeat("!", n) + "true",
		"minus":        "a = " + strings.Repeat("- ", n) + "1",
		"sum":          "a = 1" + strings.Repeat(" + 1", n),
		"conditionals": "a = " + strings.Repeat("true ? 1 : ", n) + "1",
		"indexes":      "a = f()" + strings.Repeat("[0]", n),
		"attributes":   "a = f()" + strings.Repeat(".a[*]", n),
		"directives":   `a = "` + strings.Repeat("%{ if true }", n) + strings.Repeat("%{ endif }", n) + `"`,
		"long heredoc": "a = <<EOT\n" + strings.Repeat("'\"\\\" \n", n) + "EOT\n",
		"calls":        "a = " + strings.Repeat("f(", n) + strings.Repeat(")", n),
	} {
		_, warnings := hcl.Extract(files{"main.tf": content}.repo())
		if len(warnings) != 1 || warnings[0].Code != model.WarnParse || warnings[0].Line < 1 {
			t.Errorf("%s: warnings %+v", name, warnings)
		}
	}
}

func TestExponentialLocalsAreGivenUpWithAWarning(t *testing.T) {
	var b strings.Builder
	b.WriteString("locals {\n  a0 = \"" + strings.Repeat("x", 60_000) + "\"\n")
	for i := 1; i <= 40; i++ {
		name, previous := "a"+strings.Repeat("i", i), "a"+strings.Repeat("i", i-1)
		if i == 1 {
			previous = "a0"
		}
		b.WriteString("  " + name + " = \"" + strings.Repeat("${local."+previous+"}", 12) + "\"\n")
	}
	b.WriteString("}\n")
	last := "local.a" + strings.Repeat("i", 40)
	comps, _ := hcl.Extract(files{"main.tf": b.String() + cluster(last)}.repo())
	if len(comps) != 1 || comps[0].Spec.Known() {
		t.Errorf("got %+v", comps)
	}
}

func TestLongChainOfLocalsDoesNotExhaustTheStack(t *testing.T) {
	var b strings.Builder
	b.WriteString("locals {\n")
	const n = 20_000
	name := func(i int) string { return "a" + strconv.Itoa(i) }
	for i := range n {
		b.WriteString(name(i) + " = local." + name(i+1) + "\n")
	}
	b.WriteString("}\n")
	comps, _ := hcl.Extract(files{"main.tf": b.String() + cluster("local."+name(0))}.repo())
	if len(comps) != 1 || comps[0].Spec.Known() {
		t.Errorf("got %+v", comps)
	}
}

func TestOrdinaryLargeFilesAreNotTakenForHostileOnes(t *testing.T) {
	var b strings.Builder
	b.WriteString("locals {\n  list = [\n")
	for range 20_000 {
		b.WriteString("    { a = var.b.c[0].d, e = \"${var.f}-${var.g}\" }, # note\n")
	}
	b.WriteString("  ]\n  doc = <<EOT\n")
	for range 5_000 {
		b.WriteString("%{ if var.a }${var.b}%{ endif }\n")
	}
	b.WriteString("EOT\n")
	for i := range 5_000 {
		b.WriteString("  a" + strconv.Itoa(i) + " = var.a.b.c\n")
	}
	b.WriteString("}\n")
	f := files{"main.tf": b.String() + cluster(`"1.31"`)}
	if comps, warnings := hcl.Extract(f.repo()); len(comps) != 1 || len(warnings) != 0 {
		t.Errorf("got %d components, warnings %+v", len(comps), warnings)
	}
}

func TestVariableFileOfASubdirectoryBelongsToTheNearestModuleAbove(t *testing.T) {
	comps := wantComponents(t, files{
		"live/main.tf":                           cluster("var.v"),
		"live/variables.tf":                      `variable "v" { default = "1.36" }`,
		"live/env/prod.tfvars":                   `v = "1.31"`,
		"live/env/eu/terraform.tfvars":           `v = "1.32"`,
		"live/env/x.auto.tfvars":                 `v = "1.33"`,
		"live/modules/own/main.tf":               cluster("var.v"),
		"live/modules/own/sets/prod.auto.tfvars": `v = "1.30"`,
		"elsewhere/prod.tfvars":                  `v = "1.29"`,
	},
		"live/main.tf:2 platform eks 1.31", "live/main.tf:2 platform eks 1.32", "live/main.tf:2 platform eks 1.33",
		"live/main.tf:2 platform eks 1.36",
		"live/modules/own/main.tf:2 platform eks ?", "live/modules/own/main.tf:2 platform eks 1.30")
	for i, want := range []string{"env/prod.tfvars", "env/eu/terraform.tfvars", "env/x.auto.tfvars"} {
		if comps[i].Via != "var.v (var-file "+want+")" {
			t.Errorf("via %q, want %s", comps[i].Via, want)
		}
	}
}

func TestVariableFileBelowTheRootModule(t *testing.T) {
	f := files{"main.tf": cluster("var.v"), "workspaces/prod.tfvars": `v = "1.31"`, "workspaces/bad.tfvars": "v = = 1"}
	wantComponents(t, f, "main.tf:2 platform eks ?", "main.tf:2 platform eks 1.31")
	wantWarnings(t, f, "parse-error workspaces/bad.tfvars:1")
}

func TestVariableSetReachesABlockThroughLocals(t *testing.T) {
	wantComponents(t, files{
		"main.tf": cluster("local.a.v") + `locals {
  a    = merge(local.b, {})
  b    = { v = var.v }
  args = "--feature-gates=${var.gates}"
}
variable "v" { default = "1.36" }
variable "gates" { default = "WinDSR=true" }`,
		"env/prod.tfvars": "v = \"1.31\"\ngates = \"NodeSwap=true\"",
	}, "main.tf:2 platform eks 1.31", "main.tf:2 platform eks 1.36",
		"main.tf:7 k8s-feature-gate NodeSwap NodeSwap=true", "main.tf:7 k8s-feature-gate WinDSR WinDSR=true")
}

func TestManyVariableSetsOfALargeModuleAreReadCompletely(t *testing.T) {
	var b strings.Builder
	for i := range 2_000 {
		b.WriteString("resource \"x\" \"r" + strconv.Itoa(i) + "\" {\n  a = [\"b\", { c = \"d\" }, { e = [1, 2, 3, 4] }]\n}\n")
	}
	f := files{"main.tf": cluster("var.v") + b.String()}
	for i := range 1_500 {
		f["env/v"+strconv.Itoa(i)+".tfvars"] = `v = "1.` + strconv.Itoa(i) + `"`
	}
	comps, warnings := hcl.Extract(f.repo())
	if len(comps) != 1_501 || len(warnings) != 0 {
		t.Errorf("got %d components, warnings %+v", len(comps), warnings)
	}
}
