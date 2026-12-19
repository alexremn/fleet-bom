// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// goodRule is a minimal valid file; tests break one thing at a time.
const goodRule = `schema_version: 1
rules:
  - id: ACME-1
    title: Old tool
    severity: high
    category: eol
    matchers:
      - kind: image
        names: [tool]
        version: "<2"
        note: Ask the platform team.
    remediation: Upgrade.
    references: [https://example.com/a]
`

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadText(t *testing.T, content string) ([]*model.Rule, error) {
	t.Helper()
	return catalog.Load([]string{writeFile(t, t.TempDir(), "rules.yaml", content)})
}

func mustLoad(t *testing.T, content string) []*model.Rule {
	t.Helper()
	rules, err := loadText(t, content)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return rules
}

func embedded(t *testing.T) []*model.Rule {
	t.Helper()
	rules, err := catalog.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	return rules
}

func seedRule(t *testing.T, id string) []*model.Rule {
	t.Helper()
	rules, err := catalog.Select(embedded(t), []string{id})
	if err != nil {
		t.Fatalf("Select(%s): %v", id, err)
	}
	return rules
}

func ruleIDs(rules []*model.Rule) string {
	var ids []string
	for _, rule := range rules {
		ids = append(ids, rule.ID)
	}
	return strings.Join(ids, " ")
}

func image(t *testing.T, ref string) model.Component {
	t.Helper()
	c, ok := model.NewImage(ref)
	if !ok {
		t.Fatalf("NewImage(%q) refused", ref)
	}
	return c
}

func component(kind model.Kind, name, ver string) model.Component {
	return model.New(kind, name, ver, version.ParseSpec(ver, version.Semver))
}

// outcome is how one component fares against the rules.
func outcome(t *testing.T, rules []*model.Rule, c model.Component) version.Outcome {
	t.Helper()
	findings := catalog.Match(rules, []model.Component{c})
	switch len(findings) {
	case 0:
		return version.NoMatch
	case 1:
		return findings[0].Outcome
	}
	t.Fatalf("%d findings for one component: %+v", len(findings), findings)
	return version.NoMatch
}

func query(t *testing.T, expr string) []*model.Rule {
	t.Helper()
	rules, err := catalog.ParseQuery(expr, embedded(t))
	if err != nil {
		t.Fatalf("ParseQuery(%q): %v", expr, err)
	}
	return rules
}

func wantError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one with %q", parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err, part)
		}
	}
}
