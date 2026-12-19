// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

func TestSelectorBecomesOneSyntheticRule(t *testing.T) {
	rules := query(t, " image:node@>=26.0.0 <26.3.1 ")

	if len(rules) != 1 || len(rules[0].Matchers) != 1 {
		t.Fatalf("rules = %+v", rules)
	}
	r := rules[0]
	if r.ID != "QUERY" || r.Title != "image:node@>=26.0.0 <26.3.1" || r.Source != "query" || r.Severity != "" || r.Category != "" {
		t.Errorf("rule = %+v", *r)
	}
	if m := r.Matchers[0]; m.Kind != model.KindImage || m.Names[0] != "node" || m.Version != ">=26.0.0 <26.3.1" {
		t.Errorf("matcher = %+v", m)
	}
}

func TestAdvisoryIDYieldsTheCatalogRuleUnchanged(t *testing.T) {
	rules := embedded(t)
	got, err := catalog.ParseQuery("K8S-1.38-REMOVED-GATES", rules)
	if err != nil || len(got) != 1 || got[0] != rules[2] {
		t.Errorf("ParseQuery = %v, %v", got, err)
	}
}

func TestAdvisoryIDOfACustomRuleIsFound(t *testing.T) {
	custom := mustLoad(t, ruleWith("CVE-2026-1", "low", `{names: [tool]}`))
	got, err := catalog.ParseQuery("CVE-2026-1", catalog.Merge(embedded(t), custom))
	if err != nil || ruleIDs(got) != "CVE-2026-1" {
		t.Errorf("ParseQuery = %v, %v", got, err)
	}
}

func TestQuerySelectsWhatItSays(t *testing.T) {
	const none, possible, confirmed = version.NoMatch, version.Possible, version.Confirmed
	nvmrc := component(model.KindRuntime, "node", "26.1.0")
	gate := model.NewGate("DisableCloudProviders", "false")
	checkout := component(model.KindAction, "actions/checkout", "4")
	pdb := component(model.KindAPI, "policy/v1beta1/PodDisruptionBudget", "")
	aws := component(model.KindProvider, "hashicorp/aws", "5.80.0")
	tests := []struct {
		expr string
		c    model.Component
		want version.Outcome
	}{
		{"node@>=26.0.0 <26.3.1", nvmrc, confirmed},
		{"node@>=26.0.0 <26.3.1", image(t, "node:26.3.0-alpine"), confirmed},
		{"node@>=26.0.0 <26.3.1", image(t, "node:26.3.1"), none},
		{"node@>=26.0.0 <26.3.1", image(t, "node:26"), possible},
		{"image:node@26.*", image(t, "node:26-alpine"), confirmed},
		{"image:node@26.*", image(t, "node:24"), none},
		{"image:node@26.*", nvmrc, none},
		{"k8s-feature-gate:DisableCloudProviders", gate, confirmed},
		{"k8s-feature-gate:DisableCloudProviders", model.NewGate("NodeSwap", "true"), none},
		{"K8S-1.38-REMOVED-GATES", model.NewGate("NodeSwap", "true"), confirmed},
		{"K8S-1.38-REMOVED-GATES", gate, none},
		{"node", image(t, "node"), confirmed},
		{"platform:eks@<1.35", component(model.KindPlatform, "eks", "1.33"), confirmed},
		{"gha-action:actions/*@<5", checkout, confirmed},
		{"k8s-api:policy/v1beta1/*", pdb, confirmed},
		{"terraform-provider:hashicorp/aws@<6", aws, confirmed},
		// Typed in a hurry, and still clear.
		{"node@26.3", image(t, "node:26.3.1"), confirmed},
		{"node@26.3", image(t, "node:26.4.0"), none},
		{"Node@26", nvmrc, confirmed},
		{"NODE@26", nvmrc, confirmed},
		{"Node", nvmrc, confirmed},
		{"nodejs@26", nvmrc, confirmed},
		{"golang", image(t, "golang:1.26"), confirmed},
		{"python3@3", component(model.KindRuntime, "python", "3.12.1"), confirmed},
		{"node @ >= 26", nvmrc, confirmed},
		{"node@v26", nvmrc, confirmed},
		{"Image:node@26", image(t, "node:26.1.0"), confirmed},
		{"image: node@26", image(t, "node:26.1.0"), confirmed},
		{"DisableCloudProviders", gate, confirmed},
		{"actions/checkout@v4", checkout, confirmed},
		{"docker.io/library/node@26", image(t, "node:26.1.0"), confirmed},
		{"policy/v1beta1/PodDisruptionBudget", pdb, confirmed},
		{"image:node26", image(t, "acme/node26"), confirmed},
		{"eks-eol@*", image(t, "acme/eks-eol:1.0"), confirmed},
		{"image:eks-eol", image(t, "acme/eks-eol"), confirmed},
	}
	for _, tt := range tests {
		if got := outcome(t, query(t, tt.expr), tt.c); got != tt.want {
			t.Errorf("%q on %s %s %q = %s, want %s", tt.expr, tt.c.Kind, tt.c.Name, tt.c.Version, got, tt.want)
		}
	}
}

func TestWrongQueriesSayWhatToType(t *testing.T) {
	tests := []struct {
		expr string
		want []string
	}{
		{"", []string{"empty query"}},
		{"  ", []string{"empty query"}},
		{"NOPE-1", []string{`no advisory "NOPE-1" in the catalog; a component query is lower case (for example "node@>=26") or has a kind prefix`}},
		{"foo:bar", []string{`unknown kind "foo"; kinds are: runtime, image, gha-action, gha-runtime, k8s-feature-gate, k8s-api, platform, terraform-provider, helm-chart`}},
		{"image:node:26", []string{`use "@" before the version: image:node@26`}},
		{"image:node:26.1.0-alpine", []string{`use "@" before the version: image:node@26.1.0`}},
		{"image:localhost:5000/team/app", []string{"image:team/app"}},
		{"node:26", []string{`unknown kind "node"`, `use "@" before the version: node@26`}},
		{"ghcr.io/acme/app:1.2", []string{`use "@" before the version: ghcr.io/acme/app@1.2`}},
		{"@26", []string{"name"}},
		{"image:", []string{"name"}},
		{"image:@26", []string{"name"}},
		{"node@", []string{`nothing after "@"`, "quote"}},
		{"node@ ", []string{`nothing after "@"`}},
		{"node@latest", []string{`"latest"`}},
		{"node@=>26", []string{`"=>"`}},
		{"node@>=27 <26", []string{"selects no version"}},
		{"node@26, php@8", []string{"php@8"}},
		{"node@26.1.0-alpine", []string{"-alpine", "26.1.0"}},
		{"node@26-alpine", []string{"-alpine", "26"}},
		{"image:node@sha256:0123", []string{"sha256"}},
		{"k8s-feature-gate:NodeSwap@1", []string{"k8s-feature-gate takes no version"}},
		{"k8s-api:policy/v1beta1/*@1", []string{"k8s-api takes no version"}},
		{"k8s-feature-gate:NodeSwap=true", []string{"use k8s-feature-gate:NodeSwap"}},
		{"node >=26", []string{`use "@" before the version: node@>=26`}},
		{"node>=26", []string{`use "@" before the version: node@>=26`}},
		{"node 26", []string{`use "@" before the version: node@26`}},
		{"node 26.1.0 || 27", []string{`use "@" before the version: node@26.1.0 || 27`}},
		{"node php", []string{`"node php"`}},
		{"node,php", []string{`"node,php"`}},
		{"node26", []string{"node@26"}},
		{"nodejs26.x", []string{"node@26.x"}},
		{"python-3.12", []string{"python@3.12", "image:python-3.12"}},
		{"gha-runtime:node20", []string{"gha-runtime:node@20"}},
		{"n\u043ede", []string{"name"}},
		{"nod[e", []string{"nod[e"}},
		{"image:ghcr.io/acme/**", []string{"**"}},
		{"image:ghcr.io/acme/", []string{"ghcr.io/acme"}},
		{"k8s-api:policy/v1beta1", []string{"k8s-api:policy/v1beta1/*"}},
		{"policy/v1beta1", []string{"policy/v1beta1/*"}},
		{"k8s-api:PodDisruptionBudget", []string{"k8s-api:*/*/PodDisruptionBudget"}},
		{"k8s-api:*/PodDisruptionBudget", []string{"k8s-api:*/*/PodDisruptionBudget"}},
		{"gha-action:checkout@v4", []string{"owner/"}},
		{"terraform-provider:aws@<6", []string{"hashicorp/aws"}},
		// An advisory that is typed wrong must not become a component name.
		{"k8s-1.38-removed-gates", []string{"K8S-1.38-REMOVED-GATES"}},
		{"K8s-1.38-Removed-Gates", []string{"K8S-1.38-REMOVED-GATES"}},
		{"k8s_1.38_removed_gates", []string{"K8S-1.38-REMOVED-GATES"}},
		{"k8s-1.38-removed-gate", []string{"K8S-1.38-REMOVED-GATES"}},
		{"K8S-1.38-REMOVED-GATE", []string{`no advisory "K8S-1.38-REMOVED-GATE"`, "K8S-1.38-REMOVED-GATES"}},
		{"k8s-1.38", []string{"K8S-1.38-REMOVED-GATES"}},
		{"node-26", []string{"NODE-26-JSON-PARSE"}},
		{"eks-eol", []string{"EKS-EOL-VERSIONS", "eks-eol@*"}},
		{"php-8.2", []string{"PHP-8.2-EOL"}},
		{"K8S-*", []string{"advisory"}},
		{"cve-2026-143945", []string{"NODE-26-JSON-PARSE"}},
		{"CVE-2026-143945", []string{"NODE-26-JSON-PARSE"}},
		{"CVE_2026_143945", []string{"NODE-26-JSON-PARSE"}},
		{"cve-2026-1", []string{`no advisory "cve-2026-1"`}},
		{"GHSA-aaaa-bbbb-cccc", []string{`no advisory "GHSA-aaaa-bbbb-cccc"`}},
	}
	for _, tt := range tests {
		rules, err := catalog.ParseQuery(tt.expr, embedded(t))
		if err == nil {
			t.Errorf("%q: accepted as %+v", tt.expr, rules[0].Matchers)
			continue
		}
		for _, part := range tt.want {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%q: error %q does not contain %q", tt.expr, err, part)
			}
		}
	}
}

func TestCVEPrefixOfAnotherCVEIsNotAMention(t *testing.T) {
	_, err := catalog.ParseQuery("cve-2026-14394", embedded(t))
	if err == nil || strings.Contains(err.Error(), "NODE-26") {
		t.Errorf("error = %v, want one that names no rule", err)
	}
}

// What an error tells the user to type must itself be a query that works.
func FuzzParseQuery(f *testing.F) {
	for _, seed := range []string{"node@>=26", "image:node:26", "node >=26", "K8S-1.38", "a[@", "k8s-api:v1", "*:*", "x@1||", "node26"} {
		f.Add(seed)
	}
	rules, err := catalog.Embedded()
	if err != nil {
		f.Fatal(err)
	}
	components := []model.Component{{Kind: model.KindImage, Name: "node", Qualified: "docker.io/library/node"}, model.NewGate("NodeSwap", "")}
	f.Fuzz(func(t *testing.T, expr string) {
		selected, err := catalog.ParseQuery(expr, rules)
		if (err == nil) != (len(selected) == 1) {
			t.Fatalf("%q: %d rules, error %v", expr, len(selected), err)
		}
		catalog.Match(selected, components)
		if err == nil {
			return
		}
		if _, hint, found := strings.Cut(err.Error(), `use "@" before the version: `); found {
			if _, err := catalog.ParseQuery(hint, rules); err != nil {
				t.Fatalf("%q suggests %q, which fails: %v", expr, hint, err)
			}
		}
	})
}

func FuzzLoad(f *testing.F) {
	f.Add([]byte(goodRule))
	f.Add([]byte("schema_version: 1\nrules: &r [*r]\n"))
	f.Add([]byte(ruleWith("X-1", "low", "&m {<<: *m, names: [a]}")))
	f.Fuzz(func(t *testing.T, content []byte) {
		rules, err := loadText(t, string(content))
		if (err == nil) != (len(rules) > 0) {
			t.Fatalf("%d rules, error %v", len(rules), err)
		}
	})
}
