// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

const workflow = `on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
`

func TestQueryExitCodes(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})
	broken := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc, "package.json": brokenPackage})

	wantCode(t, invoke(t, "query", "node@26", dir), exitFindings)
	wantCode(t, invoke(t, "query", "NODE-26-JSON-PARSE", dir), exitFindings)
	wantCode(t, invoke(t, "query", "node@24", dir), exitClean)
	wantCode(t, invoke(t, "query", "node@26", broken), exitFindings)
	wantCode(t, invoke(t, "query", "node@24", broken), exitError)
}

func TestBadQueriesAreErrors(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no expression", nil, "arg"},
		{"empty expression", []string{"", dir}, "empty query"},
		{"unknown advisory", []string{"NODE-99", dir}, `"NODE-99"`},
		{"unknown kind", []string{"pod:node", dir}, `unknown kind "pod"`},
		{"bad constraint", []string{"node@=>26", dir}, "=>"},
		{"missing path", []string{"node", dir + "-nope"}, "cannot scan"},
		{"bad format", []string{"-o", "xml", "node", dir}, "xml"},
		{"--org with a path", []string{"--org", "acme", "node", dir}, "take no path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantUsageError(t, invoke(t, append([]string{"query"}, tt.args...)...), tt.want)
		})
	}
}

func TestQueryFindsAnAdvisoryOfACustomCatalog(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{"Dockerfile": "FROM busybox:1.36\n"})
	custom := writeFile(t, t.TempDir()+"/acme.yaml", rule("ACME-BUSYBOX", "busybox", "low"))

	wantCode(t, invoke(t, "query", "--catalog", custom, "ACME-BUSYBOX", dir), exitFindings)
}

func TestAQueryWithoutAMatchSaysWhatHasThatName(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{
		".nvmrc": cleanNvmrc, "Dockerfile": "FROM node:24.1.0\nFROM node:24.2.0\n", ".github/workflows/ci.yml": workflow,
	})
	tests := []struct {
		name, query, want string
	}{
		{"range too narrow", "node@26", `note: 3 components are named "node", but not with the kind and version of the query: 1 runtime, 2 image`},
		{"wrong kind", "platform:node", `note: 3 components are named "node"`},
		{"one component", "gha-action:actions/checkout@5", `note: 1 component is named "actions/checkout"`},
		{"action without its owner", "checkout@v4", `note: no component is named "checkout"; GitHub Actions and Terraform ` +
			`providers are named owner/name, for example actions/checkout`},
		{"name with an owner", "acme/nothing", `note: no component is named "acme/nothing"` + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := invoke(t, "query", tt.query, dir)

			wantCode(t, res, exitClean)
			wantText(t, "stderr", res.stderr, tt.want)
		})
	}
}

func TestAnImageBehindAnUnresolvedRegistryIsFound(t *testing.T) {
	for file, content := range map[string]string{
		"Dockerfile": "ARG REGISTRY\nFROM ${REGISTRY}/acme/app:1.4.0\n",
		"main.tf": "variable \"registry\" {}\nresource \"google_cloud_run_service\" \"a\" {\n  template {\n    spec {\n      containers {\n" +
			"        image = \"${var.registry}/acme/app:1.4.0\"\n      }\n    }\n  }\n}\n",
		"pod.yaml": "apiVersion: v1\nkind: Pod\nmetadata: {name: a}\nspec:\n  containers:\n    - {name: a, image: \"${REGISTRY}/acme/app:1.4.0\"}\n",
		".github/workflows/ci.yml": "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    container: ${{ vars.REGISTRY }}/acme/app:1.4.0\n" +
			"    steps: [{run: make}]\n",
	} {
		t.Run(file, func(t *testing.T) {
			dir := repoDir(t, "app", map[string]string{file: content})

			wantCode(t, invoke(t, "query", "image:acme/app", dir), exitFindings)
			partly := invoke(t, "query", "image:ghcr.io/acme/app", dir)
			wantCode(t, partly, exitFindings)
			wantText(t, "stdout", partly.stdout, "registry or path not resolved statically")
			other := invoke(t, "query", "image:ghcr.io/acme/app@2", dir)
			wantCode(t, other, exitClean)
			wantText(t, "stderr", other.stderr, `note: 1 component is named "ghcr.io/acme/app", but not with the kind and version`)
			wantText(t, "stderr", invoke(t, "query", "image:ghcr.io/other/app", dir).stderr, `note: no component is named "ghcr.io/other/app"`)
		})
	}
}

func TestAnAdvisoryWithoutAMatchNeedsNoExplanation(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": cleanNvmrc})

	res := invoke(t, "query", "NODE-26-JSON-PARSE", dir)

	wantCode(t, res, exitClean)
	if strings.Contains(res.stderr, "note") {
		t.Errorf("stderr = %q", res.stderr)
	}
}
