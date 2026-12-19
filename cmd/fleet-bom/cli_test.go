// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/catalog"
)

// result is what one run leaves behind.
type result struct {
	code           int
	stdout, stderr string
}

// invoke runs the program in-process without any environment variable.
func invoke(t *testing.T, args ...string) result {
	t.Helper()
	return invokeWith(t.Context(), t, nil, args...)
}

func invokeWith(ctx context.Context, t *testing.T, env map[string]string, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(ctx, args, &stdout, &stderr, func(name string) string { return env[name] })
	return result{code, stdout.String(), stderr.String()}
}

// repoDir writes the files of one repository into a directory called name.
func repoDir(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range files {
		writeFile(t, filepath.Join(dir, path), content)
	}
	return dir
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantCode(t *testing.T, res result, code int) {
	t.Helper()
	if res.code != code {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", res.code, code, res.stdout, res.stderr)
	}
}

func wantText(t *testing.T, name, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("%s does not contain %q:\n%s", name, part, got)
		}
	}
}

// wantUsageError expects exit code 1, one line on stderr and no report.
func wantUsageError(t *testing.T, res result, parts ...string) {
	t.Helper()
	wantCode(t, res, exitError)
	if res.stdout != "" {
		t.Errorf("stdout = %q, want nothing", res.stdout)
	}
	if !strings.HasPrefix(res.stderr, "fleet-bom: ") || strings.Count(res.stderr, "\n") != 1 {
		t.Errorf("stderr = %q, want one line that starts with the name of the program", res.stderr)
	}
	wantText(t, "stderr", res.stderr, parts...)
}

// report is the part of the JSON output that the tests look at.
type report struct {
	Summary struct {
		Repos, Files, Components, Findings int
		Complete                           bool
	}
	Findings []struct {
		Rule     string `json:"rule_id"`
		Severity string
		Match    string
		Repo     string
		File     string
		Line     int
		Owners   []string
	}
	Warnings []struct{ Code, Repo, File string }
}

func decode(t *testing.T, res result) report {
	t.Helper()
	var r report
	if err := json.Unmarshal([]byte(res.stdout), &r); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s\nstderr: %s", err, res.stdout, res.stderr)
	}
	return r
}

// Content that the tests use. The severity is that of the seed rule.
const (
	criticalNvmrc   = "26.1.0\n"                                                        // NODE-26-JSON-PARSE, critical
	mediumTerraform = "resource \"aws_eks_cluster\" \"x\" {\n  version = \"1.33\"\n}\n" // EKS-EOL-VERSIONS, medium
	cleanNvmrc      = "24.11.0\n"                                                       // nothing
	brokenPackage   = `{"engines": {"node": `                                           // parse-error
	unresolvedImage = "ARG IMAGE\nFROM $IMAGE\nFROM node:24.1.0\n"                      // one note, no finding
)

func TestVersionPrintsTheVersionAndTheDateOfTheRules(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		res := invoke(t, arg)

		wantCode(t, res, exitClean)
		if want := "fleet-bom dev\nbuilt-in rules as of " + catalog.AsOf + "\n"; res.stdout != want {
			t.Errorf("%s: stdout = %q, want %q", arg, res.stdout, want)
		}
	}
}

func TestWithoutACommandTheHelpIsShown(t *testing.T) {
	res := invoke(t)

	wantCode(t, res, exitClean)
	wantText(t, "stdout", res.stdout, "scan", "query", "catalog", "version", "Exit codes")
}

func TestMistypedCommandsAreErrors(t *testing.T) {
	wantUsageError(t, invoke(t, "bogus"), `unknown command "bogus"`)
	wantUsageError(t, invoke(t, "catalog", "valdiate"), `unknown command "valdiate"`)
	wantUsageError(t, invoke(t, "version", "x"), "x")
	wantUsageError(t, invoke(t, "scan", "--no-such-flag"), "--no-such-flag")
}

func TestHostileFileNamesCannotControlTheTerminalOrTheRunner(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{
		"a\x1b[31m##[error]\u202e\u200b/package.json": brokenPackage,
	})

	res := invoke(t, "scan", dir)

	wantCode(t, res, exitError)
	for _, bad := range []string{"\x1b", "##[", "\u202e", "\u200b"} {
		if strings.Contains(res.stderr, bad) {
			t.Errorf("stderr contains %q: %q", bad, res.stderr)
		}
	}
}
