// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/catalog"
)

func TestCustomRuleReplacesTheEmbeddedRuleWithTheSameID(t *testing.T) {
	custom := mustLoad(t, ruleWith("PHP-8.2-EOL", "critical", `{names: [php]}`))
	custom = append(custom, mustLoad(t, ruleWith("ACME-1", "low", `{names: [tool]}`))...)
	seeds := embedded(t)

	merged := catalog.Merge(seeds, custom)

	want := "ACME-1 EKS-EOL-VERSIONS GHA-DEPRECATED-NODE K8S-1.38-REMOVED-GATES NODE-26-JSON-PARSE PHP-8.2-EOL"
	if got := ruleIDs(merged); got != want {
		t.Fatalf("merged = %s, want %s", got, want)
	}
	if php := merged[5]; php.Severity != "critical" || php.Source == "embedded" {
		t.Errorf("PHP-8.2-EOL is %s from %q, want the custom rule", php.Severity, php.Source)
	}
	if seeds[4].Severity != "medium" {
		t.Error("Merge changed its input")
	}
}

func TestSelectKeepsTheListedRulesInCatalogOrder(t *testing.T) {
	rules, err := catalog.Select(embedded(t), []string{"PHP-8.2-EOL", " EKS-EOL-VERSIONS", "PHP-8.2-EOL"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ruleIDs(rules); got != "EKS-EOL-VERSIONS PHP-8.2-EOL" {
		t.Errorf("selected %s", got)
	}
}

func TestSelectRefusesWhatWouldSilentlySelectNothing(t *testing.T) {
	tests := []struct {
		ids  []string
		want []string
	}{
		{[]string{"EKS-EOL-VERSIONS", "NOPE-1", "NOPE-2"}, []string{`no advisory "NOPE-1"`, `no advisory "NOPE-2"`}},
		{[]string{"php-8.2-eol"}, []string{"PHP-8.2-EOL"}},
		{[]string{"PHP-8.2-EOF"}, []string{"PHP-8.2-EOL"}},
		{[]string{"CVE-2026-143945"}, []string{"NODE-26-JSON-PARSE"}},
		{[]string{""}, []string{"empty advisory ID"}},
		{nil, []string{"no advisory ID given"}},
	}
	for _, tt := range tests {
		_, err := catalog.Select(embedded(t), tt.ids)
		wantError(t, err, tt.want...)
	}
}
