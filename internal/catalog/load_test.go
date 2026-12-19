// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/catalog"
)

func TestLoadReadsEveryFieldOfARule(t *testing.T) {
	path := writeFile(t, t.TempDir(), "acme.yaml", goodRule)

	rules, err := catalog.Load([]string{path})
	if err != nil {
		t.Fatal(err)
	}

	r := rules[0]
	m := r.Matchers[0]
	got := fmt.Sprint(len(rules), r.ID, r.Title, r.Severity, r.Category, r.Remediation, r.References, m.Kind, m.Names,
		m.Version, m.Constraint, m.Note)
	want := fmt.Sprint(1, "ACME-1", "Old tool", "high", "eol", "Upgrade.", "[https://example.com/a]", "image", "[tool]",
		"<2", "<2", "Ask the platform team.")
	if got != want || r.Source != path {
		t.Errorf("rule = %s from %q\nwant   %s from %q", got, r.Source, want, path)
	}
}

func TestLoadReadsADirectoryOneLevelDeep(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "b.yaml", ruleWith("B-1", "low", `{names: [b]}`))
	writeFile(t, dir, "a.yml", ruleWith("C-1", "low", `{names: [c]}`))
	writeFile(t, dir, "README.md", "not a rule")
	if err := os.Mkdir(filepath.Join(dir, "deeper"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "deeper"), "d.yaml", "broken: [")

	rules, err := catalog.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}

	if got := ruleIDs(rules); got != "B-1 C-1" {
		t.Errorf("rules = %s, want B-1 C-1 (sorted by ID)", got)
	}
	if rules[0].Source != dir {
		t.Errorf("source = %q, want the path as given", rules[0].Source)
	}
}

func TestLoadReportsFilesOfADirectoryInNameOrder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "b.yml", "x: 1")
	writeFile(t, dir, "a.yaml", "x: 1")

	_, err := catalog.Load([]string{dir})

	wantError(t, err, "a.yaml: ", "b.yml: ")
	if strings.Index(err.Error(), "a.yaml") > strings.Index(err.Error(), "b.yml") {
		t.Errorf("not in name order: %v", err)
	}
}

func TestLoadRefusesWhatWouldLeaveNoRules(t *testing.T) {
	dir := t.TempDir()
	tests := map[string]string{
		filepath.Join(dir, "missing.yaml"): "missing.yaml",
		dir:                                "no *.yaml or *.yml file",
		writeFile(t, t.TempDir(), "empty.yaml", ""):                                 "empty.yaml: the file is empty",
		writeFile(t, t.TempDir(), "comment.yaml", "# later\n"):                      "the file is empty",
		writeFile(t, t.TempDir(), "norules.yaml", "schema_version: 1\nrules: []\n"): "rules: at least one is required",
		"": "empty catalog path",
	}
	for path, want := range tests {
		_, err := catalog.Load([]string{path})
		wantError(t, err, want)
	}
}

func TestLoadWithoutPathsGivesNoRules(t *testing.T) {
	if rules, err := catalog.Load(nil); err != nil || len(rules) != 0 {
		t.Errorf("Load(nil) = %v, %v", rules, err)
	}
}

func TestDuplicateIDsInTheCustomSetAreAnError(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, dir, "a.yaml", goodRule)
	b := writeFile(t, dir, "b.yaml", goodRule)
	_, err := catalog.Load([]string{a, b})
	wantError(t, err, "b.yaml: rule ACME-1: id: already used in "+a)

	_, err = loadText(t, goodRule+strings.SplitAfter(goodRule, "rules:\n")[1])
	wantError(t, err, "rules.yaml: rule ACME-1: id: already used")
}

// One break per line: what to replace in goodRule, with what, and what the
// error must say after the file name.
func TestInvalidRulesAreRejectedWithFileRuleAndField(t *testing.T) {
	tests := []struct{ old, new, want string }{
		{"id: ACME-1", "id: acme-1", `rules[0]: id: "acme-1"`},
		{"id: ACME-1", "id: A", `rules[0]: id: "A"`},
		{"- id: ACME-1\n    title", "- title", "rules[0]: id: "},
		{"title: Old tool", "title: ' '", "rule ACME-1: title: is required"},
		{"title: Old tool", "title:", "rule ACME-1: title: is required"},
		{"    title: Old tool\n", "", "rule ACME-1: title: is required"},
		{"title: Old tool", `title: "a\nb"`, "rule ACME-1: title: must be one line"},
		{"title: Old tool", "title: " + strings.Repeat("é", 201), "rule ACME-1: title: is longer than 200 characters"},
		{"severity: high", "severity: High", `rule ACME-1: severity: unknown severity "High"`},
		{"    severity: high\n", "", "rule ACME-1: severity: "},
		{"category: eol", "category: cves", `rule ACME-1: category: unknown category "cves"; use cve, deprecation, feature-gate or eol`},
		{"kind: image", "kind: images", `rule ACME-1: matchers[0]: kind: unknown kind "images"; kinds are: runtime, image, `},
		{"kind: image", "kind:", "rule ACME-1: matchers[0]: kind: is empty"},
		{"names: [tool]", "names: []", "rule ACME-1: matchers[0]: names: at least one is required"},
		{"        names: [tool]\n", "", "rule ACME-1: matchers[0]: names: at least one is required"},
		{"names: [tool]", "names: [a, '']", "rule ACME-1: matchers[0]: names[1]: "},
		{"names: [tool]", "names: [a b]", "rule ACME-1: matchers[0]: names[0]: "},
		{"names: [tool]", "names: ['[a']", "rule ACME-1: matchers[0]: names[0]: "},
		{"names: [tool]", "names: tool", "rule ACME-1: line "},
		{`"<2"`, `"=>2"`, `rule ACME-1: matchers[0]: version: unexpected "=>"`},
		{`"<2"`, `">=3 <2"`, "rule ACME-1: matchers[0]: version: "},
		{`"<2"`, `""`, "rule ACME-1: matchers[0]: version: is empty"},
		{`"<2"`, `~`, "rule ACME-1: matchers[0]: version: is empty"},
		{`"<2"`, `!!null null`, "rule ACME-1: matchers[0]: version: is empty"},
		{`"<2"`, `!!str`, "rule ACME-1: matchers[0]: version: is empty"},
		// YAML reads an unquoted "!=2" as a tag and drops it.
		{`"<2"`, `!=2 <4`, `rule ACME-1: matchers[0]: version: unexpected YAML tag "!=2"; put the value in quotes`},
		{"kind: image", "kind: k8s-api", "rule ACME-1: matchers[0]: version: k8s-api takes no version"},
		{"kind: image", "kind: k8s-feature-gate", "rule ACME-1: matchers[0]: version: k8s-feature-gate takes no version"},
		{`note: Ask the platform team.`, `severity: urgent`, `rule ACME-1: matchers[0]: severity: unknown severity "urgent"`},
		{`note: Ask the platform team.`, `note: "a\nb"`, "rule ACME-1: matchers[0]: note: must be one line"},
		{`note: Ask the platform team.`, `note: ""`, "rule ACME-1: matchers[0]: note: is empty"},
		{"remediation: Upgrade.", "remediation: ''", "rule ACME-1: remediation: is required"},
		{"references: [https://example.com/a]", "references: []", "rule ACME-1: references: at least one is required"},
		{"https://example.com/a", "example.com/a", "rule ACME-1: references[0]: "},
		{"https://example.com/a", "ftp://example.com/a", "rule ACME-1: references[0]: "},
		{"https://example.com/a", "https:///a", "rule ACME-1: references[0]: "},
		{"https://example.com/a", "javascript:alert(1)", "rule ACME-1: references[0]: "},
		{"    version:", "    versions:", `rule ACME-1: line 10: unknown field "versions"`},
		{"category:", "categorie:", `rule ACME-1: line 6: unknown field "categorie"`},
		{"rules:", "extra: 1\nrules:", `line 2: unknown field "extra"`},
		{"severity: high", "severity: high\n    severity: low", `rule ACME-1: line `},
		{"schema_version: 1", "schema_version: 2", "schema_version: 2 is not supported; this fleet-bom reads 1"},
		{"schema_version: 1\n", "", "schema_version: is required"},
		{"category: eol", "category: [", "yaml"},
	}
	for _, tt := range tests {
		if !strings.Contains(goodRule, tt.old) {
			t.Fatalf("goodRule has no %q", tt.old)
		}
		_, err := loadText(t, strings.Replace(goodRule, tt.old, tt.new, 1))
		if err == nil {
			t.Errorf("%q instead of %q: accepted", tt.new, tt.old)
			continue
		}
		if want := "rules.yaml: " + tt.want; tt.want != "yaml" && !strings.Contains(err.Error(), want) {
			t.Errorf("%q instead of %q:\n got %v\nwant %s", tt.new, tt.old, err, want)
		}
	}
}

func TestAllErrorsOfAFileAreReportedTogether(t *testing.T) {
	bad := strings.NewReplacer("severity: high", "severity: hi", "    version:", "    versions:", "https:", "").Replace(goodRule)
	_, err := loadText(t, bad)
	wantError(t, err, "severity: ", `unknown field "versions"`, "references[0]: ")
	for line := range strings.Lines(err.Error()) {
		if !strings.Contains(line, "rules.yaml: rule ACME-1: ") {
			t.Errorf("line does not name file and rule: %q", line)
		}
	}
}

func TestSecondYAMLDocumentIsAnError(t *testing.T) {
	_, err := loadText(t, goodRule+"---\n"+goodRule)
	wantError(t, err, "rules.yaml: ", "more than one YAML document")
	_, err = loadText(t, goodRule+"---\nfoo: [")
	wantError(t, err, "rules.yaml: ")
}

// A rule name that no component can have would report every fleet as clean.
func TestNamesThatCannotMatchAnythingAreRejected(t *testing.T) {
	for matcher, want := range map[string]string{
		`{names: ["node:26"]}`:                                                       `write names: ["node"] and version: "26"`,
		`{names: ["node@>=26"]}`:                                                     `write names: ["node"] and version: ">=26"`,
		`{names: ["node26"]}`:                                                        `write names: ["node"] and version: "26"`,
		`{names: ["n\u043ede"]}`:                                                     "names[0]: ",
		`{names: ["a,b"]}`:                                                           "names[0]: ",
		`{names: ["library/"]}`:                                                      "names[0]: ",
		`{kind: image, names: ["ghcr.io/acme/**"]}`:                                  "**",
		`{kind: k8s-api, names: ["policy/v1beta1"]}`:                                 "policy/v1beta1/*",
		`{kind: k8s-api, names: ["PodDisruptionBudget"]}`:                            "*/*/PodDisruptionBudget",
		`{kind: k8s-api, names: ["policy/*"]}`:                                       "policy/*/*",
		`{kind: k8s-feature-gate, names: ["NodeSwap=true"]}`:                         "NodeSwap",
		`{kind: k8s-feature-gate, names: ["node-swap"]}`:                             "names[0]: ",
		`{kind: gha-action, names: ["checkout"]}`:                                    "owner/",
		`{kind: terraform-provider, names: ["aws"]}`:                                 "hashicorp/aws",
		`{kind: terraform-provider, names: ["registry.terraform.io/hashicorp/aws"]}`: "hashicorp/aws",
		`{names: [node], version: "<26.1.0-alpine"}`:                                 "26.1.0",
	} {
		_, err := loadText(t, ruleWith("X-1", "low", matcher))
		if err == nil {
			t.Errorf("%s: accepted", matcher)
			continue
		}
		wantError(t, err, "rules.yaml: rule X-1: matchers[0]: ", want)
	}
}

func TestAnchorsAndMergeKeysAreAllowedInModeration(t *testing.T) {
	rules := mustLoad(t, ruleWith("X-1", "low", `&m {names: [node], version: "<26"}`, `{<<: *m, version: "<27"}`))
	if got := rules[0].Matchers[1]; got.Version != "<27" || got.Names[0] != "node" {
		t.Errorf("merged matcher = %+v", got)
	}
}

func TestHostileYAMLGivesAnErrorQuickly(t *testing.T) {
	manyKeys := strings.Builder{}
	for i := range 60000 {
		fmt.Fprintf(&manyKeys, "k%d: 1\n", i)
	}
	bomb := "a0: &a0 [x,x,x,x,x,x,x,x,x]\n"
	for i := 1; i < 10; i++ {
		ref := fmt.Sprintf("*a%d", i-1)
		bomb += fmt.Sprintf("a%d: &a%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(ref+",", 9), ","))
	}
	names := "&n [" + strings.TrimSuffix(strings.Repeat("a,", 100000), ",") + "]"
	tests := map[string]string{
		"many keys":       "schema_version: 1\n" + manyKeys.String(),
		"same key":        "schema_version: 1\n" + strings.Repeat("rules: 1\n", 60000),
		"many keys below": goodRule + "    x: {" + strings.ReplaceAll(manyKeys.String(), "\n", ", ") + "}\n",
		"complex key":     "schema_version: 1\n? {" + strings.ReplaceAll(manyKeys.String(), "\n", ", ") + "}\n: 1\n",
		"alias bomb":      "schema_version: 1\n" + bomb + "rules: *a9\n",
		"alias names": ruleWith("X-1", "low", "{names: "+names+"}",
			strings.TrimSuffix(strings.Repeat("{names: *n}, ", 2000), ", ")),
		"self alias":     "schema_version: 1\nrules: &r [*r]\n",
		"self merge":     ruleWith("X-1", "low", "&m {<<: *m}"),
		"deep nesting":   "schema_version: 1\nrules: " + strings.Repeat("[", 9000) + strings.Repeat("]", 9000),
		"deeper nesting": "schema_version: 1\nrules: " + strings.Repeat("[", 500000),
		"deep mapping":   "schema_version: 1\nrules: " + strings.Repeat("{a: ", 9000) + strings.Repeat("}", 9000),
		"binary":         "\x00\x01\x02\xff",
		"not a mapping":  "- 1\n",
		"scalar":         "hello",
		"too large":      goodRule + "#" + strings.Repeat("x", 2<<20),
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, err := loadText(t, content)
			wantError(t, err, "rules.yaml: ")
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("took %s", d)
			}
			if err != nil && len(err.Error()) > 1<<20 {
				t.Errorf("error text has %d bytes", len(err.Error()))
			}
		})
	}
}

func TestEndlessFileIsRefused(t *testing.T) {
	_, err := catalog.Load([]string{"/dev/zero"})
	wantError(t, err, "/dev/zero: ", "larger than")
}
