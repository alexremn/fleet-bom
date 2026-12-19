// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/catalog"
	"github.com/alexremn/fleet-bom/internal/shellwords"
)

// consoleBlock is a fenced block that shows commands with their output.
var consoleBlock = regexp.MustCompile("(?ms)^```console\n(.*?)^```$")

// summaryOnly ends a command of which a document shows the summary line.
const summaryOnly = " 2>/dev/null | tail -n 1"

// TestDocumentedCommandsPrintWhatTheDocumentsShow runs every "$ fleet-bom"
// command of a console block from the root of this repository and compares
// stdout, then stderr, with the text below it. "$ echo $?" shows the exit code.
func TestDocumentedCommandsPrintWhatTheDocumentsShow(t *testing.T) {
	atRepositoryRoot(t)
	for _, doc := range []string{"README.md", "examples/README.md"} {
		text := readFile(t, doc)
		if !consoleBlock.MatchString(text) {
			t.Errorf("%s has no console block", doc)
		}
		got := consoleBlock.ReplaceAllStringFunc(text, func(block string) string {
			return "```console\n" + replay(t, consoleBlock.FindStringSubmatch(block)[1]) + "```"
		})
		switch {
		case got == text:
		case *update:
			if err := os.WriteFile(doc, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		default:
			t.Error(firstDifference(doc, got, text))
		}
	}
}

// replay runs the commands of a block and returns the block as it should be.
func replay(t *testing.T, block string) string {
	t.Helper()
	var out strings.Builder
	code := 0
	for line := range strings.Lines(block) {
		command, isCommand := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "$ ")
		if !isCommand {
			continue
		}
		out.WriteString(line)
		if command == "echo $?" {
			fmt.Fprintln(&out, code)
			continue
		}
		command, isSummary := strings.CutSuffix(command, summaryOnly)
		res := invoke(t, arguments(t, command)...)
		code = res.code
		if isSummary {
			lines := strings.SplitAfter(res.stdout, "\n")
			out.WriteString(lines[len(lines)-2])
			continue
		}
		out.WriteString(res.stdout + res.stderr)
	}
	return out.String()
}

// arguments splits a command line and expands its patterns as the shell does.
func arguments(t *testing.T, command string) []string {
	t.Helper()
	commands := shellwords.Split(command)
	if len(commands) != 1 || commands[0][0].Text != "fleet-bom" {
		t.Fatalf("not a fleet-bom command: %s", command)
	}
	var args []string
	for _, word := range commands[0][1:] {
		args = append(args, expand(t, word.Text)...)
	}
	return args
}

// expand does what the shell does with "examples/fleet/*".
func expand(t *testing.T, word string) []string {
	t.Helper()
	if !strings.HasPrefix(word, "examples/") {
		return []string{word}
	}
	paths, err := filepath.Glob(word)
	if err != nil || len(paths) == 0 {
		t.Fatalf("no file matches %s", word)
	}
	return paths
}

// tableRow is a command with a link to its report.
var tableRow = regexp.MustCompile("(?m)^\\| `(fleet-bom [^`]+)` \\| \\[[^]]+\\]\\(([^)]+)\\) \\|$")

func TestTheExamplesLinkEveryCommandToItsReport(t *testing.T) {
	if *update {
		t.Skip("TestExampleReports writes the reports later in this run")
	}
	atRepositoryRoot(t)
	rows := tableRow.FindAllStringSubmatch(readFile(t, "examples/README.md"), -1)
	if len(rows) != 5 {
		t.Fatalf("%d commands, want 5", len(rows))
	}
	for _, row := range rows {
		path := filepath.Join("examples", row[2])
		if got, want := invoke(t, arguments(t, row[1])...).stdout, readFile(t, path); got != want {
			t.Error(firstDifference(path, got, want))
		}
	}
}

// fencedCode is any other fenced block.
var fencedCode = regexp.MustCompile("(?ms)^```(\\w*)\n(.*?)^```$")

// TestDocumentedFlagsExist keeps the README from naming a flag that is gone and
// from missing one that exists.
func TestDocumentedFlagsExist(t *testing.T) {
	atRepositoryRoot(t)
	readme := readFile(t, "README.md")
	help := invoke(t, "scan", "--help").stdout + invoke(t, "query", "--help").stdout
	flag := regexp.MustCompile(`--[a-z][a-z-]+`)
	inHelp := flag.FindAllString(help, -1)

	for _, name := range inHelp {
		if name != "--help" && !strings.Contains(readme, name) {
			t.Errorf("README.md does not mention %s", name)
		}
	}
	for _, line := range strings.Split(readme, "\n") {
		if !strings.Contains(line, "fleet-bom scan") && !strings.Contains(line, "fleet-bom query") {
			continue
		}
		for _, name := range flag.FindAllString(line, -1) {
			if !slices.Contains(inHelp, name) {
				t.Errorf("README.md uses %s, which does not exist: %s", name, line)
			}
		}
	}
}

// TestTheREADMEGivesTheDateOfTheRules keeps the date in prose equal to the one
// that the program prints.
func TestTheREADMEGivesTheDateOfTheRules(t *testing.T) {
	atRepositoryRoot(t)
	if want := "The built-in rules state the facts as of " + catalog.AsOf + " and"; !strings.Contains(readFile(t, "README.md"), want) {
		t.Errorf("README.md does not say %q", want)
	}
}

// TestTheCustomRuleOfTheREADMEIsValid validates the YAML block that shows the
// catalog format.
func TestTheCustomRuleOfTheREADMEIsValid(t *testing.T) {
	atRepositoryRoot(t)
	found := false
	for _, block := range fencedCode.FindAllStringSubmatch(readFile(t, "README.md"), -1) {
		if block[1] != "yaml" || !strings.HasPrefix(block[2], "schema_version:") {
			continue
		}
		found = true
		path := writeFile(t, filepath.Join(t.TempDir(), "rule.yaml"), block[2])
		wantCode(t, invoke(t, "catalog", "validate", path), exitClean)
	}
	if !found {
		t.Error("README.md shows no rule")
	}
}

// usesTheAction matches the Action at the root, and at its first path.
var usesTheAction = regexp.MustCompile(`^alexremn/fleet-bom(?:/action)?@`)

// TestTheWorkflowOfTheREADMEUsesInputsThatExist compares the example with the
// inputs that the Action declares.
func TestTheWorkflowOfTheREADMEUsesInputsThatExist(t *testing.T) {
	atRepositoryRoot(t)
	var action struct {
		Inputs map[string]any `yaml:"inputs"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, "action/action.yml")), &action); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, block := range fencedCode.FindAllStringSubmatch(readFile(t, "README.md"), -1) {
		var workflow struct {
			Jobs map[string]struct {
				Steps []struct {
					Uses string         `yaml:"uses"`
					With map[string]any `yaml:"with"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		if block[1] != "yaml" || yaml.Unmarshal([]byte(block[2]), &workflow) != nil {
			continue
		}
		for _, job := range workflow.Jobs {
			for _, step := range job.Steps {
				if !usesTheAction.MatchString(step.Uses) {
					continue
				}
				found = true
				for name := range step.With {
					if _, ok := action.Inputs[name]; !ok {
						t.Errorf("README.md uses the input %q, which action/action.yml does not declare", name)
					}
				}
			}
		}
	}
	if !found {
		t.Error("README.md shows no workflow that uses the Action")
	}
}
