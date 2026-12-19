// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/render"
)

func TestScanExitCodes(t *testing.T) {
	var (
		clean      = map[string]string{".nvmrc": cleanNvmrc}
		critical   = map[string]string{".nvmrc": criticalNvmrc}
		medium     = map[string]string{"main.tf": mediumTerraform}
		incomplete = map[string]string{"package.json": brokenPackage, ".nvmrc": cleanNvmrc}
		both       = map[string]string{"package.json": brokenPackage, "main.tf": mediumTerraform}
	)
	tests := []struct {
		name  string
		files map[string]string
		flags []string
		want  int
	}{
		{"a clean scan is 0", clean, nil, exitClean},
		{"any finding is 2 by default", medium, nil, exitFindings},
		{"a finding at --fail-on is 2", medium, []string{"--fail-on", "medium"}, exitFindings},
		{"a finding below --fail-on is 0", medium, []string{"--fail-on", "high"}, exitClean},
		{"a finding above --fail-on is 2", critical, []string{"--fail-on", "high"}, exitFindings},
		{"a finding hidden by --severity never fails", medium, []string{"--severity", "high", "--fail-on", "low"}, exitClean},
		{"an incomplete scan without findings is 1", incomplete, nil, exitError},
		{"an incomplete scan with findings is 2", both, nil, exitFindings},
		{"an incomplete scan with findings below --fail-on is 1", both, []string{"--fail-on", "critical"}, exitError},
		{"an incomplete scan with hidden findings is 1", both, []string{"--severity", "critical"}, exitError},
		{"an unresolved reference alone is 0", map[string]string{"Dockerfile": unresolvedImage}, nil, exitClean},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repoDir(t, "app", tt.files)

			res := invoke(t, append(append([]string{"scan"}, tt.flags...), dir)...)

			wantCode(t, res, tt.want)
		})
	}
}

func TestSeverityHidesLowerFindings(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc, "main.tf": mediumTerraform})

	all := decode(t, invoke(t, "scan", "-o", "json", dir))
	some := decode(t, invoke(t, "scan", "-o", "json", "--severity", "high", dir))

	if len(all.Findings) != 2 || len(some.Findings) != 1 || some.Findings[0].Severity != "critical" {
		t.Errorf("findings: %v without the flag, %v with --severity high", all.Findings, some.Findings)
	}
}

func TestOnlyEvaluatesTheNamedRules(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{
		".nvmrc": criticalNvmrc, "Dockerfile": "FROM php:8.2.27\nFROM scratch\n",
		"main.tf": "resource \"aws_eks_cluster\" \"x\" {\n  version = \"1.30\"\n}\n",
	})

	r := decode(t, invoke(t, "scan", "-o", "json", "--only", "PHP-8.2-EOL,EKS-EOL-VERSIONS", dir))

	if len(r.Findings) != 2 || r.Findings[0].Rule != "EKS-EOL-VERSIONS" || r.Findings[1].Rule != "PHP-8.2-EOL" {
		t.Errorf("findings = %v", r.Findings)
	}
}

func TestBadScanArgumentsAreErrorsBeforeAnythingIsPrinted(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})
	file := filepath.Join(dir, ".nvmrc")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown advisory", []string{"--only", "NODE-99", dir}, `"NODE-99"`},
		{"empty --only", []string{"--only", "", dir}, "--only"},
		{"bad severity", []string{"--severity", "urgent", dir}, "--severity"},
		{"bad fail-on", []string{"--fail-on", "High", dir}, "--fail-on"},
		{"bad format", []string{"-o", "xml", dir}, "xml"},
		{"missing path", []string{filepath.Join(dir, "nope")}, "nope"},
		{"a file as path", []string{file}, "not a directory"},
		{"empty path", []string{""}, "cannot scan"},
		{"missing catalog", []string{"--catalog", filepath.Join(dir, "nope.yaml"), dir}, "nope.yaml"},
		{"empty catalog path", []string{"--catalog", "", dir}, "empty catalog path"},
		{"missing ignore file", []string{"--ignore-file", filepath.Join(dir, "nope"), dir}, "--ignore-file"},
		{"empty ignore file path", []string{"--ignore-file", "", dir}, "--ignore-file"},
		{"--org with a path", []string{"--org", "acme", dir}, "take no path"},
		{"--repos with a path", []string{"--repos", "acme/api", dir}, "take no path"},
		{"--org without a token", []string{"--org", "acme"}, "GITHUB_TOKEN"},
		{"--repos without a token", []string{"--repos", "acme/api"}, "GITHUB_TOKEN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantUsageError(t, invoke(t, append([]string{"scan"}, tt.args...)...), tt.want)
		})
	}
}

func TestNothingToScanIsAnErrorThatNamesTheArguments(t *testing.T) {
	tests := map[string]map[string]string{
		"no supported file":          {"README.md": "# app\n"},
		"only files about the files": {"CODEOWNERS": "* @acme/a\n", "prod.tfvars": "x = 1\n"},
		"everything is ignored":      {".nvmrc": criticalNvmrc, ".fleet-bom-ignore": "*\n"},
		"an empty clone":             {".git/HEAD": "ref: refs/heads/main\n"},
	}
	for name, files := range tests {
		t.Run(name, func(t *testing.T) {
			dir := repoDir(t, "app", files)

			wantUsageError(t, invoke(t, "scan", dir), "nothing to scan", dir)
			wantUsageError(t, invoke(t, "query", "node", dir), "nothing to scan", dir)
		})
	}
}

func TestTheWorkingDirectoryIsTheDefault(t *testing.T) {
	t.Chdir(repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc}))

	res := invoke(t, "scan")

	wantCode(t, res, exitFindings)
	wantText(t, "stdout", res.stdout, "app:.nvmrc:1")
}

func TestCatalogFlagAddsAndReplacesRules(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": cleanNvmrc, "Dockerfile": "FROM busybox:1.36\n"})
	rules := t.TempDir()
	// A comma in the path must not split it.
	added := writeFile(t, filepath.Join(rules, "a,b.yaml"), rule("ACME-BUSYBOX", "busybox", "low"))
	replaced := writeFile(t, filepath.Join(rules, "c.yaml"), rule("NODE-26-JSON-PARSE", "node", "high"))

	r := decode(t, invoke(t, "scan", "-o", "json", "--catalog", added, "--catalog", replaced, dir))

	if len(r.Findings) != 2 || r.Findings[0].Rule != "NODE-26-JSON-PARSE" || r.Findings[1].Rule != "ACME-BUSYBOX" {
		t.Errorf("findings = %v", r.Findings)
	}
}

func rule(id, name, severity string) string {
	return "schema_version: 1\nrules:\n  - id: " + id + "\n    title: t\n    severity: " + severity +
		"\n    category: eol\n    matchers:\n      - names: [" + name + "]\n    remediation: r\n" +
		"    references: [https://example.com/]\n"
}

func TestIgnoreFilesRemoveFindings(t *testing.T) {
	files := map[string]string{"a/.nvmrc": criticalNvmrc, "b/.nvmrc": criticalNvmrc, "c/.nvmrc": cleanNvmrc,
		".fleet-bom-ignore": "/a/\n"}
	dir := repoDir(t, "app", files)
	extra := writeFile(t, filepath.Join(t.TempDir(), "ignore"), "/b/\n")

	own := invoke(t, "scan", dir)
	both := invoke(t, "scan", "--ignore-file", extra, dir)

	wantCode(t, own, exitFindings)
	if strings.Contains(own.stdout, "app:a/") {
		t.Errorf("a path of .fleet-bom-ignore is reported:\n%s", own.stdout)
	}
	wantCode(t, both, exitClean)
}

func TestADirectoryOfClonesIsOneRepositoryPerClone(t *testing.T) {
	parent := repoDir(t, "repos", map[string]string{
		"api/.git/HEAD": "x", "api/.nvmrc": criticalNvmrc, "api/CODEOWNERS": "* @acme/api\n",
		"web/.git/HEAD": "x", "web/.nvmrc": criticalNvmrc,
	})

	res := invoke(t, "scan", "-o", "json", parent)

	r := decode(t, res)
	if len(r.Findings) != 2 || r.Findings[0].Repo != "api" || r.Findings[1].Repo != "web" {
		t.Fatalf("findings = %v", r.Findings)
	}
	if got := r.Findings[0].Owners; len(got) != 1 || got[0] != "@acme/api" {
		t.Errorf("owners of api = %v", got)
	}
	if len(r.Findings[1].Owners) != 0 {
		t.Errorf("owners of web = %v", r.Findings[1].Owners)
	}
}

func TestWarningsAndNotesGoToStderrInEveryFormat(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{"package.json": brokenPackage, "Dockerfile": unresolvedImage})
	for _, format := range render.Formats {
		t.Run(format, func(t *testing.T) {
			res := invoke(t, "scan", "-o", format, dir)

			wantCode(t, res, exitError)
			if res.stdout == "" {
				t.Error("no report")
			}
			wantText(t, "stderr", res.stderr, "warning: app:package.json:", "[parse-error]\n",
				"note: 1 reference could not be resolved statically (see -o json)\n")
			last := "fleet-bom: scan incomplete: 1 warning; fix or list the paths in .fleet-bom-ignore\n"
			if !strings.HasSuffix(res.stderr, last) {
				t.Errorf("stderr does not end in %q:\n%s", last, res.stderr)
			}
		})
	}
}

func TestDirectoriesThatWereNotScannedAsExpectedAreNotes(t *testing.T) {
	outer := repoDir(t, "outer", map[string]string{".nvmrc": cleanNvmrc,
		"a/.github/workflows/ci.yml": workflow, "b/.github/CODEOWNERS": "* @acme/b\n"})
	empty := repoDir(t, "empty", map[string]string{"README.md": "# x\n"})

	res := invoke(t, "scan", outer, empty)

	wantCode(t, res, exitClean)
	want := "note: 2 directories look like repositories of their own, 1 argument holds no supported file (see -o json)\n"
	if res.stderr != want {
		t.Errorf("stderr = %q, want %q", res.stderr, want)
	}
}

func TestTwoRunsPrintTheSameBytes(t *testing.T) {
	files := map[string]string{"package.json": brokenPackage, ".nvmrc": criticalNvmrc, "main.tf": mediumTerraform}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		files[name+"/.git/HEAD"] = "x"
		files[name+"/.nvmrc"] = criticalNvmrc
		files[name+"/package.json"] = brokenPackage
	}
	dir := repoDir(t, "app", files)
	for _, format := range render.Formats {
		if first, second := invoke(t, "scan", "-o", format, dir), invoke(t, "scan", "-o", format, dir); first != second {
			t.Errorf("%s differs:\n%v\n%v", format, first, second)
		}
	}
}

func TestOutputToAFileHasNoColour(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	run(t.Context(), []string{"scan", dir}, out, out, func(string) string { return "" })

	content, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if len(content) == 0 || strings.Contains(string(content), "\x1b") {
		t.Errorf("output = %q", content)
	}
}

func TestACancelledScanIsAnError(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	wantUsageError(t, invokeWith(ctx, t, nil, "scan", dir), "interrupted")
}
