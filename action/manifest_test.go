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
	raw, err := os.ReadFile("action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Runs.Using != "composite" || len(m.Runs.Steps) != 1 {
		t.Fatalf("want a composite action with one step, got %q with %d", m.Runs.Using, len(m.Runs.Steps))
	}
	return m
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
