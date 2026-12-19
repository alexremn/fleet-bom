// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"slices"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

func TestSeedRulesLoadSortedByID(t *testing.T) {
	rules := embedded(t)

	want := "EKS-EOL-VERSIONS GHA-DEPRECATED-NODE K8S-1.38-REMOVED-GATES NODE-26-JSON-PARSE PHP-8.2-EOL"
	if got := ruleIDs(rules); got != want {
		t.Errorf("rules = %s, want %s", got, want)
	}
	for _, rule := range rules {
		if rule.Source != "embedded" {
			t.Errorf("%s: source = %q", rule.ID, rule.Source)
		}
	}
}

func TestRemovedGatesRuleHasThirtyNamesAndNotTheOnesRemovedEarlier(t *testing.T) {
	rules := seedRule(t, "K8S-1.38-REMOVED-GATES")

	names := rules[0].Matchers[0].Names
	if unique := slices.Compact(slices.Sorted(slices.Values(names))); len(unique) != 30 {
		t.Errorf("%d different gates, want 30", len(unique))
	}
	for _, name := range names {
		if got := outcome(t, rules, model.NewGate(name, "false")); got != version.Confirmed {
			t.Errorf("%s=false: %s", name, got)
		}
	}
	for _, gone := range []string{"DisableCloudProviders", "DisableKubeletCloudCredentialProviders"} {
		if got := outcome(t, rules, model.NewGate(gone, "true")); got != version.NoMatch {
			t.Errorf("%s was removed in 1.33 but is reported: %s", gone, got)
		}
	}
}

func TestSeedRulesSelectTheAffectedVersions(t *testing.T) {
	const none, possible, confirmed = version.NoMatch, version.Possible, version.Confirmed
	tests := []struct {
		rule string
		c    model.Component
		want version.Outcome
	}{
		{"NODE-26-JSON-PARSE", image(t, "node:26.1.0-alpine"), confirmed},
		{"NODE-26-JSON-PARSE", image(t, "ghcr.io/acme/node:26.15.0"), confirmed},
		{"NODE-26-JSON-PARSE", image(t, "node:26-alpine"), possible},
		{"NODE-26-JSON-PARSE", image(t, "node"), possible},
		{"NODE-26-JSON-PARSE", image(t, "node:26.15.1-bookworm"), none},
		{"NODE-26-JSON-PARSE", image(t, "node:24.11.0"), none},
		{"NODE-26-JSON-PARSE", image(t, "quay.io/calico/node:v26.1.0"), none},
		{"NODE-26-JSON-PARSE", component(model.KindRuntime, "nodejs", "26.1.0"), confirmed},
		{"NODE-26-JSON-PARSE", component(model.KindRuntime, "node", ">=26.0.0 <27"), possible},
		{"NODE-26-JSON-PARSE", component(model.KindRuntime, "node", "lts/*"), possible},
		{"NODE-26-JSON-PARSE", component(model.KindRuntime, "node", "27.0.0-alpha.0.3.0"), confirmed},
		{"NODE-26-JSON-PARSE", component(model.KindRuntime, "node", "27.0.0-alpha.0.4.0"), none},
		{"EKS-EOL-VERSIONS", component(model.KindPlatform, "eks", "1.31"), confirmed},
		{"EKS-EOL-VERSIONS", component(model.KindPlatform, "eks", "1.34"), confirmed},
		{"EKS-EOL-VERSIONS", component(model.KindPlatform, "eks", "1.35"), none},
		{"EKS-EOL-VERSIONS", component(model.KindPlatform, "eks", ""), possible},
		{"NODE-26-JSON-PARSE", image(t, "node:krypton-alpine"), none},
		{"NODE-26-JSON-PARSE", image(t, "node:lithium"), possible},
		{"NODE-26-JSON-PARSE", component(model.KindRuntime, "node", "lts/krypton"), none},
		{"PHP-8.2-EOL", image(t, "php:7.4-fpm"), confirmed},
		{"PHP-8.2-EOL", image(t, "php:8.2-fpm"), confirmed},
		{"PHP-8.2-EOL", image(t, "php:8.3"), none},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "actions/checkout", "4"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "actions/checkout", "5"), none},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "actions/checkout", ""), possible},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "actions/cache/restore", "4"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "shivammathur/setup-php", "2"), none},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "softprops/action-gh-release", "2"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "softprops/action-gh-release", "3"), none},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "github/codeql-action/upload-sarif", "3"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "github/codeql-action/upload-sarif", "4"), none},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "gradle/actions/setup-gradle", "4"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "peaceiris/actions-gh-pages", "2"), none}, // a Docker action
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "peaceiris/actions-gh-pages", "3"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "actions/create-release", "1"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindAction, "acme/not-in-the-list", "1"), none},
		{"GHA-DEPRECATED-NODE", component(model.KindActionRuntime, "node", "20"), confirmed},
		{"GHA-DEPRECATED-NODE", component(model.KindActionRuntime, "node", "24"), none},
	}
	for _, tt := range tests {
		if got := outcome(t, seedRule(t, tt.rule), tt.c); got != tt.want {
			t.Errorf("%s on %s %s %q = %s, want %s", tt.rule, tt.c.Kind, tt.c.Name, tt.c.Version, got, tt.want)
		}
	}
}

func TestEKSTiersDifferInSeverity(t *testing.T) {
	rules := seedRule(t, "EKS-EOL-VERSIONS")
	for ver, want := range map[string]model.Severity{"1.31": "high", "1.32": "medium", "1.34": "medium"} {
		findings := matchOne(t, rules, component(model.KindPlatform, "eks", ver))
		if findings.Severity != want || findings.Note == "" {
			t.Errorf("eks %s: severity %q note %q, want %s and a note", ver, findings.Severity, findings.Note, want)
		}
	}
}

// The rule has to stay right after 2026-12-31 without an update, so it neither
// calls PHP 8.2 supported nor gives it a lower severity than 8.1.
func TestPHP82IsAsSevereAsOlderVersions(t *testing.T) {
	rules := seedRule(t, "PHP-8.2-EOL")
	for _, ver := range []string{"7.4", "8.1", "8.2"} {
		if f := matchOne(t, rules, component(model.KindRuntime, "php", ver)); f.Severity != "high" || f.Note == "" {
			t.Errorf("php %s: severity %q note %q, want high and a note", ver, f.Severity, f.Note)
		}
	}
}
