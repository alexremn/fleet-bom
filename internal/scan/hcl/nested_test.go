// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

const eksSource = "terraform-aws-modules/eks/aws"

func TestVersionsOfNodeGroupsAreFound(t *testing.T) {
	const groups = `{
    legacy = {
      %s = "1.28"
    }
  }`
	for _, tc := range []struct{ argument, value string }{
		{"eks_managed_node_groups", strings.Replace(groups, "%s", "cluster_version", 1)},
		{"eks_managed_node_groups", strings.Replace(groups, "%s", "kubernetes_version", 1)},
		{"self_managed_node_groups", strings.Replace(groups, "%s", "k8s_version", 1)},
		{"node_groups", "[\n    {\n      cluster_version = \"1.28\"\n    }\n  ]"},
		{"eks_managed_node_group_defaults", "{\n    # note\n    cluster_version = \"1.28\"\n  }"},
	} {
		setting := tc.argument + " = " + tc.value
		for path, content := range map[string]string{
			"main.tf":              "module \"cluster\" {\n  source = \"" + eksSource + "\"\n  " + setting + "\n}",
			"terragrunt.hcl":       "terraform { source = \"tfr:///" + eksSource + "\" }\ninputs = {\n  " + setting + "\n}",
			"terragrunt.stack.hcl": "unit \"eks\" {\n  values = {\n  " + setting + "\n  }\n}",
		} {
			f := files{path: content}
			if c := only(t, f); show(c) != path+":5 platform eks 1.28" || c.Assumed != "" {
				t.Errorf("%s: got %s, assumed %q", content, show(c), c.Assumed)
			}
			wantWarnings(t, f)
		}
	}
}

func TestVersionInsideOfWrapperInputs(t *testing.T) {
	for _, tc := range []struct {
		setting string
		isEKS   bool
	}{
		{`eks = { cluster_version = "1.28" }`, true},
		{`platform = { eks_blue = { settings = { kubernetes_version = 1.28 } } }`, true},
		{`clusters = { prod = { eks_version = "1.28" } }`, true},
		{`gke = { eks_cluster_version = "1.28" }`, true},
		{`gke = { eks = { cluster_version = "1.28" } }`, true},
		{`clusters = { prod = { cluster_version = "1.28" } }`, false},
		{`clusters = { prod = { "cluster_version" = "1.28" } }`, false},
		{`clusters = [{ name = "prod", k8s_version = "1.28" }]`, false},
		{`clusters = { "${var.env}" = { cluster_version = "1.28" } }`, false},
		{`self_managed_node_groups = { a = { cluster_version = "1.28" } }`, false},
		{`node_groups = { kafka = { cluster_version = "1.28" }, vault = {} }`, false},
		{`vault = { kubernetes_version = "1.28" }`, false},
	} {
		for path, place := range map[string]string{"main.tf": "module \"platform\" {\n%s\n}", "live/terragrunt.hcl": "inputs = {\n%s\n}"} {
			f := files{path: strings.Replace(place, "%s", tc.setting, 1)}
			if c := only(t, f); show(c) != path+":2 platform eks 1.28" || c.Assumed == "" != tc.isEKS {
				t.Errorf("%s: got %s, assumed %q", tc.setting, show(c), c.Assumed)
			}
			wantWarnings(t, f)
		}
	}
}

func TestNestedVersionOfAnotherPlatformIsNotEKS(t *testing.T) {
	for _, version := range []string{`"1.28"`, "var.v"} {
		for _, setting := range []string{
			`gke = { cluster_version = %s }`,
			`aks = { prod = { kubernetes_version = %s } }`,
			`clusters = { gke = { prod = { settings = [{ k8s_version = %s }] } } }`,
			`gke_node_pools = { eu = { kubernetes_version = %s } }`,
			`azure = { kubernetes_version = %s }`,
			`kafka = { cluster_version = %s }`,
			`data = { msk = { cluster_version = %s } }`,
			`redshift = { cluster_version = %s }`,
		} {
			setting = strings.Replace(setting, "%s", version, 1)
			f := files{"main.tf": "module \"platform\" {\n  " + setting + "\n}", "live/terragrunt.hcl": "inputs = {\n  " + setting + "\n}"}
			wantComponents(t, f)
			wantWarnings(t, f)
		}
		f := files{
			"main.tf":            "module \"gke\" {\n  node_pools = { a = { cluster_version = " + version + " } }\n}",
			"gke/terragrunt.hcl": "inputs = { clusters = { a = { cluster_version = " + version + " } } }",
			"kafka/main.tf":      "module \"kafka\" {\n  clusters = { a = { cluster_version = " + version + " } }\n}",
			"other/main.tf":      "module \"eks\" {\n  gke = { a = { cluster_version = " + version + " } }\n}",
		}
		wantComponents(t, f)
		wantWarnings(t, f)
	}
}

func TestNameOfAServiceInAnEKSModuleIsNoProofEitherWay(t *testing.T) {
	const module = "module \"eks\" {\n  kafka = { cluster_version = %s }\n}"
	f := files{"main.tf": strings.Replace(module, "%s", `"3.5.1"`, 1)}
	wantComponents(t, f)
	wantWarnings(t, f)
	for _, version := range []string{`"1.28"`, "var.v"} {
		if c := only(t, files{"main.tf": strings.Replace(module, "%s", version, 1)}); c.Name != "eks" || c.Assumed == "" {
			t.Errorf("%s: got %+v", version, c)
		}
	}
	// but node groups are named after what runs on them
	if c := only(t, files{"main.tf": "module \"eks\" {\n  node_groups = { kafka = { cluster_version = \"1.28\" } }\n}"}); c.Assumed != "" || c.Version != "1.28" {
		t.Errorf("got %+v", c)
	}
}

func TestNestedVersionThroughReferences(t *testing.T) {
	const definitions = `
variable "v" { default = "1.28" }
variable "clusters" {
  default = { a = { cluster_version = "1.28" } }
}
locals {
  groups = { a = { cluster_version = "1.28" }, b = { x = 1 } }
  merged = merge({ a = { cluster_version = "1.27" }, b = {} }, { a = { cluster_version = "1.28" } })
}
`
	for argument, want := range map[string]string{
		`{ a = { cluster_version = var.v } }`:                   "main.tf:10 platform eks 1.28",
		`{ a = { cluster_version = "1.${var.minor}" } }`:        "main.tf:10 platform eks 1.??",
		`{ a = { cluster_version = var.x ? "1.28" : "1.31" } }`: "main.tf:10 platform eks ?",
		`local.groups`:                                                        "main.tf:7 platform eks 1.28",
		`local.groups.a`:                                                      "main.tf:7 platform eks 1.28",
		`local.groups[var.k]`:                                                 "main.tf:7 platform eks ?",
		`lookup(local.groups, "a", {})`:                                       "main.tf:7 platform eks ?",
		`var.x ? local.groups : {}`:                                           "main.tf:7 platform eks ?",
		`try(local.groups, {})`:                                               "main.tf:7 platform eks ?",
		`deepmerge(var.more, local.groups)`:                                   "main.tf:7 platform eks ?",
		`concat(values(local.groups), [])`:                                    "main.tf:7 platform eks 1.28",
		`{ for k, v in local.groups : k => v }`:                               "main.tf:7 platform eks 1.28",
		`{ for k, v in local.groups : k => merge(v, { x = 1 }) }`:             "main.tf:7 platform eks 1.28",
		`{ for k in ["a"] : k => { cluster_version = "1.28" } }`:              "main.tf:10 platform eks 1.28",
		`local.merged`:                                                        "main.tf:8 platform eks 1.28",
		`merge(local.groups, var.more)`:                                       "main.tf:7 platform eks ?",
		`merge(local.groups, { c = {} })`:                                     "main.tf:7 platform eks 1.28",
		`merge({ x = 1 }, var.x ? { a = { cluster_version = "1.28" } } : {})`: "main.tf:10 platform eks ?",
		`var.clusters`:                                                        "main.tf:4 platform eks 1.28",
		`{ "${var.name}-a" = { cluster_version = "1.28" }, "${var.name}-b" = {} }`: "main.tf:10 platform eks 1.28",
	} {
		f := files{"main.tf": definitions + "module \"eks\" { groups = " + argument + " }\n"}
		wantComponents(t, f, want)
		wantWarnings(t, f)
	}
}

func TestBothSidesOfAConditionBetweenNestedVersionsAreFound(t *testing.T) {
	wantComponents(t, files{"terragrunt.hcl": `inputs = {
  eks = local.new ? {
    a = { cluster_version = "1.31" }
  } : {
    a = { cluster_version = "1.28" }
  }
}`}, "terragrunt.hcl:3 platform eks ?", "terragrunt.hcl:5 platform eks ?")
}

func TestNestedVersionsOfALoopOverModules(t *testing.T) {
	const clusters = `locals {
  clusters = {
    eu  = { eks = { cluster_version = "1.28" }, cluster_version = "1.29" }
    gke = { cluster_version = "1.27" }
  }
}
`
	f := files{"a/main.tf": clusters + "module \"platform\" {\n  for_each = local.clusters\n  settings = each.value\n}"}
	wantComponents(t, f, "a/main.tf:3 platform eks 1.28", "a/main.tf:3 platform eks 1.29")
	wantWarnings(t, f)
	f = files{"a/main.tf": clusters + "module \"platform\" {\n  for_each = local.clusters\n  settings = each.value.eks\n}"}
	wantComponents(t, f, "a/main.tf:3 platform eks 1.28")
	f = files{"a/main.tf": clusters + "module \"eks\" {\n  for_each = local.clusters\n  cluster_version = each.value.cluster_version\n}"}
	wantComponents(t, f, "a/main.tf:9 platform eks ?")
}

func TestVersionThatSeveralModulesShareIsReportedOnceAndNotAsAGuess(t *testing.T) {
	const shared = "locals {\n  settings = { cluster_version = \"1.28\" }\n}\n"
	const guess, sure = "module \"addons\" { settings = local.settings }\n", "module \"eks\" { settings = local.settings }\n"
	const doubt = "module \"eks-old\" { settings = var.x ? local.settings : {} }\n"
	for _, modules := range []string{guess + sure + doubt, doubt + sure + guess, sure + doubt + guess} {
		f := files{"main.tf": shared + modules}
		if c := only(t, f); show(c) != "main.tf:2 platform eks 1.28" || c.Assumed != "" {
			t.Errorf("%s: got %s, assumed %q", modules, show(c), c.Assumed)
		}
	}
	f := files{"terragrunt.hcl": "locals {\n  c = { cluster_version = \"1.28\" }\n}\ninputs = merge(local.c, { eks = local.c })"}
	wantComponents(t, f, "terragrunt.hcl:2 platform eks 1.28")
}

func TestNestedVersionCopiedFromAClusterIsOneNote(t *testing.T) {
	f := files{"main.tf": `locals {
  g = { a = { cluster_version = module.eks.cluster_version } }
}
module "a" { node_groups = local.g }
module "eks" { node_groups = local.g }`}
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved main.tf:2 ~ cluster declared elsewhere")
}

func TestOnlyTheKeysOfTheTopLevelCountInNestedObjects(t *testing.T) {
	f := files{"main.tf": `module "eks" {
  source          = "` + eksSource + `"
  cluster_version = null
  addons          = { vpc = { version = "1.28", addon_version = "1.28", cluster_version = null } }
  names           = { for k, v in local.clusters : k => v.name }
}
locals { clusters = { a = { cluster_version = "1.28", name = "x" } } }`}
	wantComponents(t, f)
	wantWarnings(t, f)
}

func TestNestedVersionFromVariableFiles(t *testing.T) {
	f := files{
		"main.tf":         "variable \"clusters\" { default = {} }\nmodule \"eks\" {\n  clusters = var.clusters\n}",
		"env/prod.tfvars": "clusters = {\n  a = { cluster_version = \"1.28\" }\n  b = { cluster_version = \"" + canary + "\" }\n}",
	}
	comps := wantComponents(t, f, "env/prod.tfvars:2 platform eks 1.28", "env/prod.tfvars:3 platform eks ?")
	if len(comps) == 2 && comps[0].Via != "(var-file env/prod.tfvars)" {
		t.Errorf("via %q", comps[0].Via)
	}
	if shown := strings.Join(lines(comps), "\n"); strings.Contains(shown, canary) {
		t.Errorf("shown in %s", shown)
	}
}

func TestKeyFromAVariableFileIsNoEvidenceForAPlatform(t *testing.T) {
	const module = "module \"platform\" {\n  clusters = { (var.k) = { cluster_version = \"1.28\" } }\n}"
	for _, k := range []string{"gke", "eks", "x"} {
		if c := only(t, files{"main.tf": module, "terraform.tfvars": `k = "` + k + `"`}); c.Assumed == "" {
			t.Errorf("%s: got %+v", k, c)
		}
	}
	wantComponents(t, files{"main.tf": module, "v.tf": `variable "k" { default = "gke" }`})
}

func TestMoreNestedVersionsThanAreFollowedGiveANote(t *testing.T) {
	var rows strings.Builder
	for i := range 150 {
		rows.WriteString("    c" + strconv.Itoa(i) + " = { eks = { cluster_version = \"1.28\" } }\n")
	}
	_, warnings := hcl.Extract(files{"main.tf": "module \"platform\" {\n  for_each = local.c\n  settings = each.value.eks\n}\nlocals {\n  c = {\n" + rows.String() + "  }\n}"}.repo())
	if len(warnings) != 1 || warnings[0].Code != model.NoteUnresolved || warnings[0].Line != 3 {
		t.Errorf("got %+v", warnings)
	}
}

func TestHostileNestingOfInputsEnds(t *testing.T) {
	const n = 60
	chains := map[string]string{
		"names":  "{ kafka%d = local.a%d, vault = local.a%d, k8s%[1]d = local.a%[2]d, eks%[1]d = local.a%[2]d }",
		"merges": "merge(local.a%[2]d, local.a%[2]d)",
		"either": "var.x ? local.a%[2]d : { b = local.a%[2]d }",
		"lists":  "[local.a%[2]d, { b = local.a%[2]d }]",
		"loops":  "{ for k, v in { x = local.a%[2]d } : k => { a = v, b = local.a%[2]d } }",
	}
	for name, step := range chains {
		var b strings.Builder
		b.WriteString("locals {\n  a0 = { cluster_version = \"1.28\" }\n")
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "  a%d = %s\n", i, fmt.Sprintf(strings.ReplaceAll(step, "%d", "%[2]d"), i, i-1))
		}
		b.WriteString("  loop = { eks = local.loop, m = merge(local.loop, local.loop) }\n}\n")
		comps, warnings := hcl.Extract(files{"main.tf": b.String() + "module \"eks\" {\n  x = local.a60\n  y = local.loop\n}"}.repo())
		if len(comps) != 1 || comps[0].Line != 2 || len(warnings) != 0 {
			t.Errorf("%s: got %+v, %+v", name, comps, warnings)
		}
	}
}

func TestDeeplyNestedVersionIsFound(t *testing.T) {
	const deep = 300
	wantComponents(t, files{"main.tf": "module \"eks\" {\n  z = " + strings.Repeat("{ a = ", deep) + `{ cluster_version = "1.27" }` + strings.Repeat(" }", deep) + "\n}"},
		"main.tf:2 platform eks 1.27")
}

func TestNestedVersionBehindAKeyThatIsNotKnownIsFound(t *testing.T) {
	const clusters = `locals { clusters = { (var.k) = { cluster_version = "1.31" } } }` + "\n"
	for _, member := range []string{
		`lookup(local.clusters, "a", {})`, `local.clusters["a"]`, `local.clusters.a`, `{ (var.k) = { cluster_version = "1.31" } }["a"]`,
	} {
		comps, _ := hcl.Extract(files{"main.tf": clusters + `module "eks" { x = ` + member + " }\n"}.repo())
		if len(comps) != 1 || comps[0].Raw != "1.31" {
			t.Errorf("%s: %+v", member, comps)
		}
	}
}

func TestKeyOfANodeGroupThatNamesAPlatformCounts(t *testing.T) {
	wantComponents(t, files{"main.tf": `module "platform" {
  worker_clusters = {
    azure = { kubernetes_version = "1.28" }
    gke   = { cluster_version = "1.28" }
    kafka = { kubernetes_version = "1.29" }
  }
}`}, "main.tf:5 platform eks 1.29")
}

func TestLongNamesAroundNestedVersionsTakeNoExtraTime(t *testing.T) {
	long := strings.Repeat("a", 400_000)
	objects := strings.Repeat("{ k8s_version = \"1.28\" },\n", 2_000)
	for name, content := range map[string]string{
		"label":  "module \"" + long + "\" {\n x = [\n" + objects + "]\n}",
		"source": "module \"a\" {\n source = \"./" + long + "\"\n x = [\n" + objects + "]\n}",
		"key":    "locals { x = {\n \"" + long + "\" = {}\n} }\n" + strings.Repeat("module \"a\" { x = local.x }\n", 2_000),
	} {
		start := time.Now()
		hcl.Extract(files{"main.tf": content}.repo())
		if d := time.Since(start); d > 10*time.Second { // it was a minute
			t.Errorf("%s: took %s", name, d)
		}
	}
}

func TestManyNestedArgumentsDoNotKeepOthersFromBeingRead(t *testing.T) {
	var b strings.Builder
	b.WriteString("locals {\n  c = {\n")
	for i := range 800 {
		fmt.Fprintf(&b, "    k%d = { tags = { a = var.x }, env = { b = var.x }, dns = [var.x] }\n", i)
	}
	b.WriteString("  }\n}\n")
	for i := range 300 {
		fmt.Fprintf(&b, "module \"m%d\" { config = local.c }\n", i)
	}
	comps, _ := hcl.Extract(files{"main.tf": b.String() + "locals { v = \"1.28\" }\n" + cluster("local.v")}.repo())
	if len(comps) != 1 || comps[0].Version != "1.28" {
		t.Errorf("got %+v", comps)
	}
}
