// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// ruleWith builds a valid rule file around the given matchers (flow mappings).
func ruleWith(id, severity string, matchers ...string) string {
	return fmt.Sprintf(`schema_version: 1
rules:
  - id: %s
    title: t
    severity: %s
    category: cve
    matchers: [%s]
    remediation: r
    references: [https://example.com]
`, id, severity, strings.Join(matchers, ", "))
}

func matchOne(t *testing.T, rules []*model.Rule, c model.Component) model.Finding {
	t.Helper()
	findings := catalog.Match(rules, []model.Component{c})
	if len(findings) != 1 {
		t.Fatalf("%s %s: %d findings, want 1", c.Name, c.Version, len(findings))
	}
	return findings[0]
}

func TestMatcherSelectsByKindAndNamePattern(t *testing.T) {
	tests := []struct {
		matcher string
		c       model.Component
		want    bool
	}{
		{`{names: [node]}`, image(t, "node:26"), true},
		{`{names: [node]}`, component(model.KindRuntime, "node", "26"), true},
		{`{kind: image, names: [node]}`, component(model.KindRuntime, "node", "26"), false},
		{`{names: [nod]}`, image(t, "node:26"), false},
		{`{names: [php, node]}`, image(t, "node:26"), true},
		{`{names: [NoDe]}`, image(t, "node:26"), true},
		{`{names: [NODESWAP]}`, model.NewGate("NodeSwap", "true"), true},
		{`{kind: gha-action, names: ["actions/*"]}`, component(model.KindAction, "actions/checkout", "4"), true},
		{`{kind: gha-action, names: ["actions/*"]}`, component(model.KindAction, "actions/cache/save", "4"), false},
		{`{kind: k8s-api, names: ["policy/v1beta1/*"]}`, component(model.KindAPI, "policy/v1beta1/PodDisruptionBudget", ""), true},
		{`{kind: k8s-api, names: ["policy/v1beta1/*"]}`, component(model.KindAPI, "policy/v1/PodDisruptionBudget", ""), false},
		// Images also by every suffix of registry and path.
		{`{kind: image, names: [library/node]}`, image(t, "node:26"), true},
		{`{kind: image, names: [docker.io/library/node]}`, image(t, "node:26"), true},
		{`{kind: image, names: [docker.io/node]}`, image(t, "node:26"), true},
		{`{kind: image, names: [library/node]}`, image(t, "docker.io/node:26"), true},
		{`{kind: image, names: [docker.io/node]}`, image(t, "acme/node:26"), false},
		{`{kind: image, names: ["ghcr.io/acme/*"]}`, image(t, "ghcr.io/acme/api:1"), true},
		{`{kind: image, names: ["acme/api"]}`, image(t, "ghcr.io/acme/api:1"), true},
		{`{kind: image, names: ["ghcr.io/acme/*"]}`, image(t, "ghcr.io/other/api:1"), false},
		// A namesake is found by its path, not as the runtime.
		{`{kind: image, names: [node]}`, image(t, "quay.io/calico/node:v3"), false},
		{`{kind: image, names: [calico/node]}`, image(t, "quay.io/calico/node:v3"), true},
		// Names as people write them in files, not as the BOM normalises them.
		{`{names: [nodejs]}`, image(t, "node:26"), true},
		{`{names: [golang]}`, component(model.KindRuntime, "go", "1.26"), true},
		{`{names: [golang]}`, image(t, "golang:1.26"), true},
		{`{kind: image, names: ["golang*"]}`, image(t, "golang:1.26"), true},
		{`{names: [php-fpm]}`, image(t, "bitnami/php-fpm:8.2"), true},
		{`{kind: image, names: [nodejs22-debian12]}`, image(t, "gcr.io/distroless/nodejs22-debian12"), true},
		{`{names: [golang]}`, component(model.KindChart, "go", "1"), false},
	}
	for _, tt := range tests {
		rules := mustLoad(t, ruleWith("X-1", "low", tt.matcher))
		if got := outcome(t, rules, tt.c) != version.NoMatch; got != tt.want {
			t.Errorf("%s on %s %s: matched = %v, want %v", tt.matcher, tt.c.Kind, tt.c.Raw, got, tt.want)
		}
	}
}

func TestFindingCarriesOutcomeAndReason(t *testing.T) {
	rules := mustLoad(t, ruleWith("X-1", "low", `{names: [node], version: ">=26.0.0 <26.15.1"}`))
	tests := []struct {
		ref     string
		outcome version.Outcome
		reason  string
	}{
		{"node:26.1.0", version.Confirmed, ""},
		{"node:26.3", version.Confirmed, `every version "26.3" can resolve to is selected`},
		{"node:26", version.Possible, `"26" can resolve to versions inside and outside the selected range`},
		{"node", version.Possible, "version unknown: no tag (defaults to latest)"},
	}
	for _, tt := range tests {
		f := matchOne(t, rules, image(t, tt.ref))
		if f.Outcome != tt.outcome || f.Reason != tt.reason {
			t.Errorf("%s: %s %q, want %s %q", tt.ref, f.Outcome, f.Reason, tt.outcome, tt.reason)
		}
		if f.Rule != rules[0] {
			t.Errorf("%s: finding does not point to its rule", tt.ref)
		}
	}
}

func TestMatcherWithoutVersionConfirmsEveryVersion(t *testing.T) {
	rules := mustLoad(t, ruleWith("X-1", "low", `{names: [node]}`))
	for _, ref := range []string{"node", "node:26", "node:alpine"} {
		if got := outcome(t, rules, image(t, ref)); got != version.Confirmed {
			t.Errorf("%s: %s", ref, got)
		}
	}
}

// A component whose identity is a guess (a "kubernetes_version" that may not be
// EKS) is never confirmed, however exact its version is.
// hidden is an image whose name came from a variable file: it goes by the
// expression in print and by its real name in a match.
func hidden(t *testing.T, name string) model.Component {
	t.Helper()
	c := image(t, name+":26.1.0")
	c.Name, c.Qualified, c.Hidden = "${var.b}", "${var.b}", name
	return c
}

func TestHiddenNameMatchesAsTheSameImageInPlainSight(t *testing.T) {
	queries := []string{
		"image:acme/app", "image:ghcr.io/acme/app", "image:app", "app", "image:acme/*", "image:ghcr.io/*/app", "image:ghcr.io/acme",
		"node", "nodejs", "image:node@26.*", "image:node@<26", "image:library/node", "image:docker.io/node",
		"image:docker.io/library/node", "image:nodejs-22", "image:calico/node", "calico-node", "golang", "php", "runtime:node",
	}
	for _, name := range []string{
		"ghcr.io/acme/app", "GHCR.io/Acme/App", "docker.io/library/node", "docker.io/library/nodejs", "quay.io/calico/node",
		"gcr.io/distroless/nodejs22-debian12", "registry.access.redhat.com/ubi9/nodejs-22", "docker.io/library/golang",
		"docker.io/bitnami/php-fpm", "localhost:5000/node",
	} {
		plain := image(t, name+":26.1.0")
		for _, expr := range queries {
			want := outcome(t, query(t, expr), plain)
			if got := outcome(t, query(t, expr), hidden(t, name)); got != want {
				t.Errorf("%q for hidden %s: %s, want %s as in plain sight", expr, name, got, want)
			}
		}
	}
	if outcome(t, query(t, "image:acme/app@26.1.0"), hidden(t, "ghcr.io/acme/app")) != version.Confirmed {
		t.Error("acme/app does not find the hidden image")
	}
	odd := hidden(t, "ghcr.io/acme/app")
	odd.Hidden = "ghcr.io/acme corp/app" // no valid reference, yet it has a name
	if outcome(t, query(t, "image:app"), odd) != version.Confirmed {
		t.Error("app does not find a hidden name that is no valid reference")
	}
}

func TestShownNameOfAHiddenComponentIsNotMatched(t *testing.T) {
	c := hidden(t, "ghcr.io/acme/app")
	c.Name, c.Qualified = "node", "docker.io/library/node"
	if got := outcome(t, query(t, "node"), c); got != version.NoMatch {
		t.Errorf("the shown name matches: %s", got)
	}
}

func TestHiddenNameOfAnotherKindIsNormalisedLikeAVisibleOne(t *testing.T) {
	for _, tc := range []struct {
		kind       model.Kind
		name, expr string
	}{
		{model.KindRuntime, "NodeJS", "runtime:node"},
		{model.KindChart, "Redis", "helm-chart:redis"},
		{model.KindFeatureGate, "SomeGate", "k8s-feature-gate:SomeGate"},
	} {
		c := component(tc.kind, "${var.b}", "1.0.0")
		c.Hidden = tc.name
		if got := outcome(t, query(t, tc.expr), c); got != version.Confirmed {
			t.Errorf("%q for hidden %s: %s", tc.expr, tc.name, got)
		}
	}
}

func TestFindingsShowTheExpressionNotTheHiddenName(t *testing.T) {
	first, second := hidden(t, "ghcr.io/acme/app"), hidden(t, "quay.io/acme/app")
	first.Assumed, second.Assumed = "a guess", "a guess"

	findings := catalog.Match(query(t, "image:acme/app"), []model.Component{first, second})

	if len(findings) != 2 {
		t.Fatalf("%d findings, want one for each hidden name", len(findings))
	}
	for _, f := range findings {
		if f.Component.Name != "${var.b}" || f.Component.Qualified != "${var.b}" || strings.Contains(f.Reason+f.Note, "acme") {
			t.Errorf("the finding shows the name: %q %q %q", f.Component.Name, f.Component.Qualified, f.Reason)
		}
	}
}

// partial are the forms in which an image without its registry reaches Match.
func partial(t *testing.T, name string) map[string]model.Component {
	t.Helper()
	inSight := image(t, model.Unknown+"/"+name+":1.4.0")
	isHidden := inSight
	isHidden.Name, isHidden.Qualified, isHidden.Hidden = "${var.b}", "${var.b}", inSight.Qualified
	return map[string]model.Component{"visible": inSight, "hidden": isHidden}
}

func TestNameThatSaysMoreThanIsKnownOfAnImageIsPossible(t *testing.T) {
	for _, tc := range []struct {
		name, expr string
		want       version.Outcome
	}{
		{"acme/app", "image:acme/app", version.Confirmed},
		{"acme/app", "image:app@1.4.0", version.Confirmed},
		{"acme/app", "image:*/app", version.Confirmed},
		{"acme/app", "image:ghcr.io/acme/app", version.Possible},
		{"acme/app", "GHCR.io/Acme/App", version.Possible},
		{"acme/app", "image:ghcr.io/acme/app@<2", version.Possible},
		{"acme/app", "image:ghcr.io/acme/*", version.Possible},
		{"acme/app", "image:ghcr.io/*/app", version.Possible},
		{"acme/app", "image:*/acme/app", version.Possible},
		{"acme/app", "image:ghcr.io/team/acme/app", version.Possible},
		{"acme/app", "image:ghcr.io/acme/app@>2", version.NoMatch},
		{"acme/app", "image:ghcr.io/other/app", version.NoMatch},
		{"acme/app", "image:ghcr.io/xacme/app", version.NoMatch},
		{"acme/app", "image:acme/app/web", version.NoMatch},
		{"acme/app", "gha-action:x/acme/app", version.NoMatch},
		{"app", "image:acme/app", version.Possible},
		{"library/node", "image:docker.io/library/node", version.Possible},
		{"library/node", "image:docker.io/node", version.Possible},
		{"library/node", "image:ghcr.io/node", version.NoMatch},
		{"node", "image:library/node", version.Possible},
		{"node", "node", version.Confirmed},
		{"calico/node", "node", version.NoMatch},
		{"calico/node", "NODE-26-JSON-PARSE", version.NoMatch},
		{"calico/node", "calico-node", version.Confirmed},
		{"calico/node", "image:quay.io/calico/node", version.Possible},
		{"kindest/node", "node", version.NoMatch},
	} {
		for form, c := range partial(t, tc.name) {
			if got := outcome(t, query(t, tc.expr), c); got != tc.want {
				t.Errorf("%q for %s ?/%s: %s, want %s", tc.expr, form, tc.name, got, tc.want)
			}
		}
	}
}

func TestCompleteNameIsNotMatchedByAnotherRegistry(t *testing.T) {
	for _, ref := range []string{"acme/app", "docker.io/acme/app", "quay.io/acme/app"} {
		for _, c := range []model.Component{image(t, ref), hidden(t, image(t, ref).Qualified)} {
			if got := outcome(t, query(t, "image:ghcr.io/acme/app"), c); got != version.NoMatch {
				t.Errorf("ghcr.io/acme/app matches %s: %s", ref, got)
			}
		}
	}
}

func TestFindingForAnUnresolvedRegistrySaysSo(t *testing.T) {
	const why = "registry or path not resolved statically"
	c := image(t, model.Unknown+"/acme/app")
	if f := matchOne(t, query(t, "image:ghcr.io/acme/app"), c); f.Reason != why {
		t.Errorf("reason = %q", f.Reason)
	}
	ranged := matchOne(t, query(t, "image:ghcr.io/acme/app@<2"), c)
	if !strings.HasSuffix(ranged.Reason, "; "+why) || !strings.Contains(ranged.Reason, "no tag") {
		t.Errorf("reason = %q, want that of the version too", ranged.Reason)
	}
	// A matcher that names only what is known is the stronger one.
	rules := mustLoad(t, ruleWith("X-1", "low", `{names: [ghcr.io/acme/app], note: first}`, `{names: [acme/app], note: second}`))
	if f := matchOne(t, rules, c); f.Outcome != version.Confirmed || f.Note != "second" {
		t.Errorf("%s from %q, want confirmed from second", f.Outcome, f.Note)
	}
}

func TestAssumedComponentIsOnlyPossible(t *testing.T) {
	const guess = "assumed to be EKS: the module is not named"
	eks := func(ver string) model.Component {
		c := component(model.KindPlatform, "eks", ver)
		c.Assumed = guess
		return c
	}
	for _, tc := range []struct{ matcher, version, reason string }{
		{`{names: [eks], version: "<1.32"}`, "1.31.0", guess},
		{`{names: [eks], version: "<1.32"}`, "1.31", guess},
		{`{names: [eks]}`, "1.31.0", guess},
		{`{names: [eks], version: "<1.31.5"}`, "1.31", `"1.31" can resolve to versions inside and outside the selected range; ` + guess},
		{`{names: [eks], version: "<1.31.5"}`, "latest", `version unknown: "latest" is an alias, not a pinned version; ` + guess},
	} {
		f := matchOne(t, mustLoad(t, ruleWith("R-1", "high", tc.matcher)), eks(tc.version))
		if f.Outcome != version.Possible || f.Reason != tc.reason {
			t.Errorf("%s against %s: %s, reason %q, want %q", tc.version, tc.matcher, f.Outcome, f.Reason, tc.reason)
		}
	}
	rules := mustLoad(t, ruleWith("R-1", "high", `{names: [eks], version: "<1.32"}`))
	if got := catalog.Match(rules, []model.Component{eks("1.36")}); len(got) != 0 {
		t.Errorf("a guess must not create a finding: %+v", got)
	}
}

func TestStrongestMatcherOfAnAssumedComponentStillWins(t *testing.T) {
	rules := mustLoad(t, ruleWith("R-1", "high",
		`{names: [eks], version: "<1.31.5", note: partial}`, `{names: [eks], version: "<1.32", note: whole}`))
	c := component(model.KindPlatform, "eks", "1.31")
	c.Assumed = "guess"
	if f := matchOne(t, rules, c); f.Outcome != version.Possible || f.Note != "whole" || f.Reason != "guess" {
		t.Errorf("got %s %q %q", f.Outcome, f.Note, f.Reason)
	}
}

func TestMatcherSeverityAndNoteOverrideTheRule(t *testing.T) {
	rules := mustLoad(t, ruleWith("X-1", "low",
		`{names: [node], version: "<20", severity: critical, note: very old}`,
		`{names: [node], version: ">=20"}`))

	old, recent := matchOne(t, rules, image(t, "node:18.1.0")), matchOne(t, rules, image(t, "node:22.1.0"))
	if old.Severity != "critical" || old.Note != "very old" {
		t.Errorf("first matcher: severity %q note %q", old.Severity, old.Note)
	}
	if recent.Severity != "low" || recent.Note != "" {
		t.Errorf("second matcher: severity %q note %q", recent.Severity, recent.Note)
	}
}

func TestStrongestMatcherWinsAndTiesGoToTheFirst(t *testing.T) {
	rules := mustLoad(t, ruleWith("X-1", "low",
		`{names: [node], version: "<26.1.0", note: first}`,
		`{names: [node], version: "26", note: second}`,
		`{names: [node], version: "26.x", note: third}`))

	if f := matchOne(t, rules, image(t, "node:26")); f.Note != "second" || f.Outcome != version.Confirmed {
		t.Errorf("node:26: %s from %q, want confirmed from second", f.Outcome, f.Note)
	}
	if f := matchOne(t, rules, image(t, "node")); f.Note != "first" || f.Outcome != version.Possible {
		t.Errorf("node: %s from %q, want possible from first", f.Outcome, f.Note)
	}
}

func TestFindingsAreSortedBySeverityRuleAndPlace(t *testing.T) {
	rules := append(mustLoad(t, ruleWith("B-1", "low", `{names: [node]}`)),
		append(mustLoad(t, ruleWith("A-1", "low", `{names: [node]}`)),
			mustLoad(t, ruleWith("C-1", "high", `{names: [node]}`))...)...)
	first, second := image(t, "node:26"), image(t, "node:26")
	first.File, second.File = "a", "b"

	var got []string
	for _, f := range catalog.Match(rules, []model.Component{second, first}) {
		got = append(got, f.Rule.ID+f.Component.File)
	}
	if want := "C-1a C-1b A-1a A-1b B-1a B-1b"; strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}
}
