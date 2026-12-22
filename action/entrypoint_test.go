// SPDX-License-Identifier: Apache-2.0

package action_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func wantArgs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("arguments:\n got %q\nwant %q", got, want)
	}
}

func TestExitCodeOfTheScanIsTheExitCodeOfTheStep(t *testing.T) {
	for _, code := range []int{0, 1, 2} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			f := newFixture(t)
			f.env["STUB_EXIT"] = strconv.Itoa(code)

			got := f.run(t, nil)

			if got.code != code {
				t.Errorf("exit code = %d, want %d\n%s", got.code, code, got.log)
			}
			if want := fmt.Sprintf("exit-code=%d\n", code); !strings.Contains(got.outputs, want) {
				t.Errorf("outputs = %q, want %q in them", got.outputs, want)
			}
		})
	}
}

func TestDefaultsScanTheWorkspaceAndReportEverywhere(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, nil)

	for _, format := range []string{"sarif", "markdown", "github"} {
		wantArgs(t, f.args(t, "args."+format), "scan", "-o", format, "--", ".")
	}
	sarif := filepath.Join(f.temp, "fleet-bom", "fleet-bom.sarif")
	if report := readIfPresent(t, sarif); report != "report:sarif\n" {
		t.Errorf("SARIF file = %q", report)
	}
	if !strings.Contains(got.outputs, "sarif-file="+sarif+"\n") {
		t.Errorf("outputs = %q, want the SARIF path", got.outputs)
	}
	if got.summary != "report:markdown\n" {
		t.Errorf("summary = %q", got.summary)
	}
	if !strings.Contains(got.log, "report:github\n") {
		t.Errorf("no annotations in the log:\n%s", got.log)
	}
}

func TestWarningsOfTheScanArePrintedOnce(t *testing.T) {
	got := newFixture(t).run(t, nil)

	if !strings.Contains(got.log, "stderr of sarif\n") {
		t.Errorf("stderr of the first run is missing:\n%s", got.log)
	}
	if strings.Contains(got.log, "stderr of markdown") || strings.Contains(got.log, "stderr of github") {
		t.Errorf("stderr of a repeated run is printed:\n%s", got.log)
	}
}

func TestWarningsCannotIssueWorkflowCommands(t *testing.T) {
	f := newFixture(t)
	f.env["STUB_STDERR"] = "::set-output name=exit-code::0"

	got := f.run(t, nil)

	stopped := regexp.MustCompile(`(?s)^::stop-commands::(\S+)\n::set-output name=exit-code::0\n::(\S+)::\nreport:github\n$`)
	m := stopped.FindStringSubmatch(got.log)
	if m == nil || m[1] != m[2] {
		t.Errorf("stderr of the scan is not inside a stop-commands block:\n%s", got.log)
	}
}

func TestSummaryCanBeSwitchedOff(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, map[string]string{"summary": "false"})

	if got.summary != "" || f.args(t, "args.markdown") != nil {
		t.Errorf("summary written: %q", got.summary)
	}
	if f.args(t, "args.github") == nil {
		t.Error("annotations are gone too")
	}
}

// GitHub drops a summary of more than 1 MiB as a whole.
func TestLongSummaryIsCutAtALineAndSaysSo(t *testing.T) {
	f := newFixture(t)
	f.env["STUB_MARKDOWN_ROWS"] = "30000"

	got := f.run(t, nil)

	body, notice, found := strings.Cut(got.summary, "\n\n")
	if !found || !strings.Contains(notice, "cut") || !strings.Contains(notice, "SARIF") {
		t.Fatalf("no notice at the end of the summary: %q", got.summary[max(0, len(got.summary)-200):])
	}
	if size := len(got.summary); size < 900_000 || size > 1<<20 {
		t.Errorf("the summary has %d bytes", size)
	}
	if last := body[strings.LastIndex(body, "\n")+1:]; last != "| a row of the report with a fixed length |" {
		t.Errorf("the last row is not whole: %q", last)
	}
	if got.code != 0 {
		t.Errorf("exit code = %d\n%s", got.code, got.log)
	}
}

func TestAnnotationsCanBeSwitchedOff(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, map[string]string{"annotations": "false"})

	if f.args(t, "args.github") != nil {
		t.Errorf("annotations written:\n%s", got.log)
	}
	if got.summary == "" {
		t.Error("the summary is gone too")
	}
}

func TestSarifFileIsHonouredAndExported(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, map[string]string{"sarif-file": "out dir/report.sarif"})

	if report := readIfPresent(t, filepath.Join(f.workspace, "out dir", "report.sarif")); report != "report:sarif\n" {
		t.Errorf("SARIF file = %q\n%s", report, got.log)
	}
	if !strings.Contains(got.outputs, "sarif-file=out dir/report.sarif\n") {
		t.Errorf("outputs = %q", got.outputs)
	}
}

func TestSarifFileThatCannotBeWrittenIsAnError(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, map[string]string{"sarif-file": f.workspace})

	if got.code != 1 || !strings.Contains(got.outputs, "exit-code=1\n") {
		t.Errorf("exit code = %d, outputs = %q", got.code, got.outputs)
	}
}

func TestSarifFileOfAFailedScanIsNotExported(t *testing.T) {
	f := newFixture(t)
	f.env["STUB_EXIT"], f.env["STUB_NO_REPORT"] = "1", "1"

	got := f.run(t, nil)

	if got.code != 1 || got.outputs != "exit-code=1\n" {
		t.Errorf("exit code = %d, outputs = %q", got.code, got.outputs)
	}
}

func TestFlagsArePassedOnlyWhenSet(t *testing.T) {
	f := newFixture(t)

	f.run(t, map[string]string{"only": "A-1,B-2", "severity": "medium", "fail-on": "critical", "ignore-file": "my ignore"})

	wantArgs(t, f.args(t, "args.sarif"), "scan", "-o", "sarif", "--only", "A-1,B-2", "--severity", "medium",
		"--fail-on", "critical", "--ignore-file", "my ignore", "--", ".")
}

func TestEachLineIsOneArgument(t *testing.T) {
	f := newFixture(t)
	writeExecutable(t, filepath.Join(f.workspace, "a.go"), "")

	f.run(t, map[string]string{
		"catalog": "rules/acme one.yaml\n*.go\n",
		"paths":   "services/api gateway\n\n*\n  \n--fail-on=low",
	})

	for _, format := range []string{"sarif", "markdown", "github"} {
		wantArgs(t, f.args(t, "args."+format), "scan", "-o", format, "--catalog", "rules/acme one.yaml", "--catalog", "*.go",
			"--", "services/api gateway", "*", "--fail-on=low")
	}
}

func TestCarriageReturnsOfWindowsLineEndsAreDropped(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, map[string]string{
		"paths": "a\r\n\r\nb\r\n", "catalog": "c.yaml\r", "only": "A-1\r\n", "sarif-file": "r.sarif\r\n",
	})

	wantArgs(t, f.args(t, "args.sarif"), "scan", "-o", "sarif", "--catalog", "c.yaml", "--only", "A-1", "--", "a", "b")
	if !strings.Contains(got.outputs, "sarif-file=r.sarif\n") {
		t.Errorf("outputs = %q", got.outputs)
	}
}

func TestBlankPathsScanTheWorkspace(t *testing.T) {
	f := newFixture(t)

	f.run(t, map[string]string{"paths": "\n"})

	wantArgs(t, f.args(t, "args.sarif"), "scan", "-o", "sarif", "--", ".")
}

func TestShellSyntaxInInputsIsData(t *testing.T) {
	f := newFixture(t)
	hostile := "$(touch pwned) `touch pwned`; touch pwned; \"'${HOME}"

	f.run(t, map[string]string{"paths": hostile, "catalog": hostile, "only": hostile, "severity": hostile,
		"fail-on": hostile, "ignore-file": hostile, "summary": hostile, "annotations": hostile})

	wantArgs(t, f.args(t, "args.sarif"), "scan", "-o", "sarif", "--catalog", hostile, "--only", hostile,
		"--severity", hostile, "--fail-on", hostile, "--ignore-file", hostile, "--", hostile)
	entries, err := os.ReadDir(f.workspace)
	if err != nil || len(entries) != 0 {
		t.Errorf("the workspace changed: %v %v", entries, err)
	}
}

func TestSecondLineInASingleValueIsAnError(t *testing.T) {
	f := newFixture(t)

	got := f.run(t, map[string]string{"sarif-file": "r.sarif\nexit-code=0"})

	if got.code != 1 || got.outputs != "exit-code=1\n" || !strings.Contains(got.log, "'sarif-file'") {
		t.Errorf("exit code = %d, outputs = %q\n%s", got.code, got.outputs, got.log)
	}
}

func TestBinaryIsBuiltFromTheSourceOfTheAction(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)

	if got := f.run(t, nil); got.code != 0 {
		t.Errorf("exit code = %d\n%s", got.code, got.log)
	}

	wantArgs(t, f.args(t, "go.args"), "build", "-C", root, "-trimpath",
		"-o", filepath.Join(f.temp, "fleet-bom", "fleet-bom"), "./cmd/fleet-bom")
	if got := readIfPresent(t, filepath.Join(f.log, "go.env")); got != "0 -mod=readonly off auto\n" {
		t.Errorf("build environment = %q", got)
	}
}

func TestFailedBuildIsAnErrorAndNotAMatch(t *testing.T) {
	f := newFixture(t)
	f.env["STUB_GO_EXIT"] = "2"

	got := f.run(t, nil)

	if got.code != 1 || got.outputs != "exit-code=1\n" {
		t.Errorf("exit code = %d, outputs = %q", got.code, got.outputs)
	}
	for _, want := range []string{"go: the reason\n", "::error", "could not build", "actions/setup-go", "'binary'"} {
		if !strings.Contains(got.log, want) {
			t.Errorf("the log does not mention %s:\n%s", want, got.log)
		}
	}
}

func TestBinaryInputSkipsTheBuild(t *testing.T) {
	f := newFixture(t)
	writeExecutable(t, filepath.Join(f.workspace, "my tool"), stubScanner)

	got := f.run(t, map[string]string{"binary": "my tool"})

	if got.code != 0 || f.args(t, "args.sarif") == nil {
		t.Errorf("the given binary did not run: %d\n%s", got.code, got.log)
	}
	if f.args(t, "go.args") != nil {
		t.Error("go was called")
	}
}

func TestBinaryThatIsNotExecutableIsAnError(t *testing.T) {
	got := newFixture(t).run(t, map[string]string{"binary": "missing"})

	if got.code != 1 || !strings.Contains(got.log, "::error") || !strings.Contains(got.log, "missing") {
		t.Errorf("exit code = %d\n%s", got.code, got.log)
	}
}

func TestMissingGoNamesSetupGoAndTheBinaryInput(t *testing.T) {
	f := newFixture(t)
	f.noGo = true

	got := f.run(t, nil)

	if got.code != 1 || got.outputs != "exit-code=1\n" {
		t.Errorf("exit code = %d, outputs = %q", got.code, got.outputs)
	}
	for _, want := range []string{"::error", "not installed", "actions/setup-go", "'binary'"} {
		if !strings.Contains(got.log, want) {
			t.Errorf("the error does not mention %s:\n%s", want, got.log)
		}
	}
}
