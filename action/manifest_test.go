// SPDX-License-Identifier: Apache-2.0

package action_test

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// manifest mirrors the parts of action.yml that the tests read.
type manifest struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Branding    struct {
		Icon  string `yaml:"icon"`
		Color string `yaml:"color"`
	} `yaml:"branding"`
	Inputs map[string]struct {
		Description string `yaml:"description"`
		Default     string `yaml:"default"`
	} `yaml:"inputs"`
	Outputs map[string]struct {
		Value string `yaml:"value"`
	} `yaml:"outputs"`
	Runs struct {
		Using string `yaml:"using"`
		Steps []step `yaml:"steps"`
	} `yaml:"runs"`
}

type step struct {
	ID    string            `yaml:"id"`
	Shell string            `yaml:"shell"`
	Run   string            `yaml:"run"`
	Env   map[string]string `yaml:"env"`
}

func readManifest(t *testing.T) manifest {
	t.Helper()
	var m manifest
	if err := yaml.Unmarshal([]byte(readText(t, "action.yml")), &m); err != nil {
		t.Fatal(err)
	}
	if m.Runs.Using != "composite" || len(m.Runs.Steps) != 1 {
		t.Fatalf("want a composite action with one step, got %q with %d", m.Runs.Using, len(m.Runs.Steps))
	}
	return m
}

func readText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The manifest at the root is the one that GitHub Marketplace lists; the one in
// this directory keeps "uses: alexremn/fleet-bom/action@..." working.
func TestBothManifestsDifferOnlyInThePathOfTheScript(t *testing.T) {
	const here, root = `"$GITHUB_ACTION_PATH/entrypoint.sh"`, `"$GITHUB_ACTION_PATH/action/entrypoint.sh"`
	text := readText(t, "action.yml")
	if strings.Count(text, here) != 1 {
		t.Fatalf("action/action.yml does not run %s once", here)
	}
	if strings.Replace(text, here, root, 1) != readText(t, "../action.yml") {
		t.Errorf("change action.yml and action/action.yml together: they may differ only in %s and %s", root, here)
	}
}

func TestMarketplaceAcceptsTheManifest(t *testing.T) {
	m := readManifest(t)
	if len(m.Description) == 0 || len(m.Description) >= 125 {
		t.Errorf("the description has %d characters, want fewer than 125", len(m.Description))
	}
	if m.Name == "" || m.Branding.Icon == "" || m.Branding.Color == "" {
		t.Errorf("name %q or branding %v is missing", m.Name, m.Branding)
	}
}

func TestNoExpressionIsExpandedInsideRunText(t *testing.T) {
	for _, s := range readManifest(t).Runs.Steps {
		if strings.Contains(s.Run, "${{") {
			t.Errorf("step %q expands an expression in its script: %s", s.ID, s.Run)
		}
	}
}

func TestEveryInputIsDocumentedAndReachesTheScriptThroughEnv(t *testing.T) {
	m := readManifest(t)
	passed := map[string]bool{}
	for _, value := range m.Runs.Steps[0].Env {
		passed[value] = true
	}

	want := []string{"paths", "catalog", "only", "severity", "fail-on", "ignore-file",
		"sarif-file", "summary", "annotations", "binary"}
	if len(m.Inputs) != len(want) {
		t.Errorf("action.yml has %d inputs, want %d", len(m.Inputs), len(want))
	}
	for _, name := range want {
		if m.Inputs[name].Description == "" {
			t.Errorf("input %q is missing or has no description", name)
		}
		if !passed["${{ inputs."+name+" }}"] {
			t.Errorf("input %q is not passed through env", name)
		}
	}
}

func TestOutputsComeFromTheScanStep(t *testing.T) {
	m := readManifest(t)
	for _, name := range []string{"exit-code", "sarif-file"} {
		want := "${{ steps." + m.Runs.Steps[0].ID + ".outputs." + name + " }}"
		if got := m.Outputs[name].Value; got != want {
			t.Errorf("output %q = %q, want %q", name, got, want)
		}
	}
}
