// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the reports in examples/expected")

// The example fleet, relative to the root of this repository.
var fleet = []string{
	"examples/fleet/ledger-batch", "examples/fleet/payments-api",
	"examples/fleet/platform-infra", "examples/fleet/web-frontend",
}

// expectation is a finding that a person derived from the fixture: the line it
// is on is given by its text, not by a number that a wrong report would supply.
type expectation struct {
	rule, match, severity, repo, file, text string
}

// located is a reported finding with the source line it points to.
type located struct {
	Rule     string `json:"rule_id"`
	Match    string
	Severity string
	Repo     string
	File     string
	Line     int
	Kind     string
	Name     string
	Owners   []string
	source   string
}

func atRepositoryRoot(t *testing.T) {
	t.Helper()
	t.Chdir(filepath.Join("..", ".."))
}

func overFleet(args ...string) []string { return append(args, fleet...) }

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// expectedFindings reads the table of the default scan.
func expectedFindings(t *testing.T) []expectation {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(readFile(t, "examples/expected/findings.tsv"), "\n"), "\n")
	var want []expectation
	for _, line := range lines[1:] { // the first one is the header
		f := strings.Split(line, "\t")
		if len(f) != 6 {
			t.Fatalf("findings.tsv: %d columns in %q", len(f), line)
		}
		want = append(want, expectation{f[0], f[1], f[2], f[3], f[4], f[5]})
	}
	return want
}

// rows selects lines of the table by their number, from 1.
func rows(all []expectation, numbers ...int) []expectation {
	var some []expectation
	for _, n := range numbers {
		some = append(some, all[n-1])
	}
	return some
}

// asQuery is the expectation for an ad-hoc query, which has no severity.
func asQuery(list []expectation) []expectation {
	list = slices.Clone(list)
	for i := range list {
		list[i].rule, list[i].severity = "QUERY", ""
	}
	return list
}

func locate(t *testing.T, res result) []located {
	t.Helper()
	var r struct{ Findings []located }
	if err := json.Unmarshal([]byte(res.stdout), &r); err != nil {
		t.Fatalf("%v\nstderr: %s", err, res.stderr)
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		lines := strings.Split(readFile(t, filepath.Join("examples/fleet", f.Repo, f.File)), "\n")
		if f.Line < 1 || f.Line > len(lines) {
			t.Fatalf("%s:%s has no line %d", f.Repo, f.File, f.Line)
		}
		f.source = lines[f.Line-1]
	}
	return r.Findings
}

func (w expectation) describes(f located) bool {
	return w == expectation{f.Rule, f.Match, f.Severity, f.Repo, f.File, w.text} && strings.Contains(f.source, w.text) &&
		(f.Kind != "k8s-feature-gate" || strings.Contains(w.text, f.Name)) // several gates share a line
}

// wantFindings expects exactly one finding for each expectation and no other.
func wantFindings(t *testing.T, got []located, want []expectation) {
	t.Helper()
	missing := slices.Clone(want)
	for _, f := range got {
		i := slices.IndexFunc(missing, func(w expectation) bool { return w.describes(f) })
		if i < 0 {
			t.Errorf("unexpected: %s %s %s %s:%s:%d %s", f.Rule, f.Match, f.Severity, f.Repo, f.File, f.Line, f.source)
			continue
		}
		missing = slices.Delete(missing, i, i+1)
	}
	for _, w := range missing {
		t.Errorf("missing: %+v", w)
	}
}

func TestExampleFleetHasExactlyTheExpectedFindings(t *testing.T) {
	atRepositoryRoot(t)
	want := expectedFindings(t)
	if len(want) != 36 {
		t.Fatalf("findings.tsv has %d findings, want 36", len(want))
	}

	res := invoke(t, overFleet("scan", "-o", "json")...)

	wantCode(t, res, exitFindings)
	if strings.Contains(res.stderr, "warning") {
		t.Errorf("the scan is not complete: %s", res.stderr)
	}
	wantFindings(t, locate(t, res), want)
}

func TestExampleFindingsHaveTheOwnersOfCODEOWNERS(t *testing.T) {
	atRepositoryRoot(t)
	want := expectedFindings(t)
	owners := map[int]string{
		1: "@acme/payments", 5: "@acme/platform @acme/payments", 7: "@acme/platform", 8: "@acme/platform",
		9: "@acme/platform", 19: "@acme/platform", 21: "@acme/platform @acme/sre", 30: "@acme/platform",
		31: "@acme/web-leads", 32: "@acme/web-leads", 36: "",
	}

	got := locate(t, invoke(t, overFleet("scan", "-o", "json")...))

	for row, want1 := range owners {
		i := slices.IndexFunc(got, want[row-1].describes)
		if i < 0 {
			t.Errorf("row %d is not reported", row)
		} else if have := strings.Join(got[i].Owners, " "); have != want1 {
			t.Errorf("owners of row %d = %q, want %q", row, have, want1)
		}
	}
}

func TestExampleCommands(t *testing.T) {
	atRepositoryRoot(t)
	table := expectedFindings(t)
	image := func(repo, file, text string) expectation {
		return expectation{"QUERY", "confirmed", "", repo, file, text}
	}
	tests := []struct {
		name string
		args []string
		want []expectation
		code int
	}{
		{"component and range", []string{"query", "node@>=26.0.0 <26.3.1"},
			asQuery(rows(table, 1, 2, 3, 4, 6, 8, 9, 10, 11, 13)), exitFindings},
		{"images only", []string{"query", "image:node@26.*"}, []expectation{
			image("payments-api", "Dockerfile", "FROM node:${NODE_VERSION}-alpine"),
			image("payments-api", "Dockerfile", "FROM node:26-alpine"),
			image("payments-api", ".github/workflows/ci.yml", "container: node:26.15.1-bookworm"),
			image("payments-api", "deploy/chart/values.yaml", `tag: "26.14.1"`),
			image("payments-api", "deploy/chart/templates/deployment.yaml", "node:26.2.0-alpine"),
			image("platform-infra", "terraform/services/ecs.tf", "node:26.9.0-slim"),
			image("platform-infra", "k8s/apps/report-cron.yaml", "node:26.0.0"),
		}, exitFindings},
		{"feature gate", []string{"query", "k8s-feature-gate:DisableCloudProviders"}, []expectation{
			image("platform-infra", "k8s/control-plane/kube-controller-manager.yaml", "DisableCloudProviders=false"),
		}, exitFindings},
		{"advisory", []string{"query", "K8S-1.38-REMOVED-GATES"}, rows(table, 19, 20, 21, 22, 23, 24, 25, 26), exitFindings},
		{"unknown versions only", []string{"query", "node@>=30"}, asQuery(rows(table, 10)), exitFindings},
		{"no match", []string{"query", "php@>=9"}, nil, exitClean},
		{"custom rule", []string{"scan", "--catalog", "examples/catalog", "--only", "ACME-K8S-REMOVED-APIS"}, []expectation{
			{"ACME-K8S-REMOVED-APIS", "confirmed", "high", "platform-infra", "k8s/apps/pdb.yaml", "apiVersion: policy/v1beta1"},
		}, exitFindings},
		{"one severity", []string{"scan", "--severity", "critical"}, table[:13], exitFindings},
		{"threshold above the findings", []string{"scan", "--fail-on", "critical", "--only", "EKS-EOL-VERSIONS,PHP-8.2-EOL"},
			table[26:], exitClean},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := invoke(t, overFleet(append(tt.args, "-o", "json")...)...)

			wantCode(t, res, tt.code)
			wantFindings(t, locate(t, res), tt.want)
		})
	}
}

// TestExampleReports compares the reports in examples/expected byte for byte.
// After a change, "go test ./cmd/fleet-bom -update" rewrites them; the tests
// above say whether the findings in them are right.
func TestExampleReports(t *testing.T) {
	atRepositoryRoot(t)
	reports := map[string][]string{
		"scan.txt":                   {"scan"},
		"scan.json":                  {"scan", "-o", "json"},
		"scan.md":                    {"scan", "-o", "markdown"},
		"scan.csv":                   {"scan", "-o", "csv"},
		"scan.sarif":                 {"scan", "-o", "sarif"},
		"scan.github.txt":            {"scan", "-o", "github"},
		"scan-custom-rule.txt":       {"scan", "--catalog", "examples/catalog", "--only", "ACME-K8S-REMOVED-APIS"},
		"query-node-range.txt":       {"query", "node@>=26.0.0 <26.3.1"},
		"query-node-images.txt":      {"query", "image:node@26.*"},
		"query-feature-gate.txt":     {"query", "k8s-feature-gate:DisableCloudProviders"},
		"query-advisory.txt":         {"query", "K8S-1.38-REMOVED-GATES"},
		"query-unknown-versions.txt": {"query", "node@>=30"},
	}
	for name, args := range reports {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("examples/expected", name)
			got := invoke(t, overFleet(args...)...).stdout
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			if want := readFile(t, path); got != want {
				t.Error(firstDifference(path, got, want))
			}
		})
	}
}

func firstDifference(path, got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			return fmt.Sprintf("%s:%d\n got %q\nwant %q", path, i+1, g[i], w[i])
		}
	}
	return fmt.Sprintf("%s: %d lines, want %d", path, len(g), len(w))
}
