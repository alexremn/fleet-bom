// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"bytes"
	"encoding/csv"
	"errors"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
	"github.com/alexremn/fleet-bom/internal/version"
)

var extensions = map[string]string{
	"human": "txt", "json": "json", "markdown": "md", "csv": "csv", "sarif": "sarif", "github": "github.txt",
}

func TestEveryFormatMatchesItsGoldenForAFullReport(t *testing.T) {
	for _, format := range render.Formats {
		t.Run(format, func(t *testing.T) {
			checkGolden(t, "full."+extensions[format], mustRender(t, format, fullReport(), render.Options{}))
		})
	}
}

func TestEveryFormatMatchesItsGoldenForAnEmptyReport(t *testing.T) {
	empty := model.Report{ToolVersion: "dev", Command: "scan"}
	for _, format := range render.Formats {
		t.Run(format, func(t *testing.T) {
			checkGolden(t, "empty."+extensions[format], mustRender(t, format, empty, render.Options{}))
		})
	}
}

func TestRenderingTwiceGivesIdenticalBytes(t *testing.T) {
	for _, format := range render.Formats {
		first := mustRender(t, format, fullReport(), render.Options{})
		for range 20 {
			if mustRender(t, format, fullReport(), render.Options{}) != first {
				t.Fatalf("%s: two renderings of one report differ", format)
			}
		}
	}
}

func TestUnknownFormatIsAnErrorAndWritesNothing(t *testing.T) {
	var out bytes.Buffer

	err := render.Render(&out, "xml", fullReport(), render.Options{})

	if err == nil || !strings.Contains(err.Error(), `"xml"`) || !strings.Contains(err.Error(), "sarif") {
		t.Errorf("error = %v, want one that names the format and the valid ones", err)
	}
	if out.Len() != 0 {
		t.Errorf("wrote %q", out.String())
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteErrorIsReturned(t *testing.T) {
	for _, format := range render.Formats {
		if err := render.Render(brokenWriter{}, format, fullReport(), render.Options{}); err == nil {
			t.Errorf("%s: no error from a writer that fails", format)
		}
	}
	if err := render.Rules(brokenWriter{}, "json", []*model.Rule{nodeRule}, "2026-12-19"); err == nil {
		t.Error("Rules: no error from a writer that fails")
	}
}

func TestColourAppearsOnlyInHumanFormatAndOnlyWhenAsked(t *testing.T) {
	const esc = "\x1b["
	for _, format := range render.Formats {
		if strings.Contains(mustRender(t, format, fullReport(), render.Options{}), esc) {
			t.Errorf("%s: colour without Options.Color", format)
		}
		got := strings.Contains(mustRender(t, format, fullReport(), render.Options{Color: true}), esc)
		if got != (format == "human") {
			t.Errorf("%s: colour with Options.Color = %v", format, got)
		}
	}
}

func TestColourChangesNothingButEscapeSequences(t *testing.T) {
	coloured := mustRender(t, "human", fullReport(), render.Options{Color: true})
	for _, code := range []string{"\x1b[1;31m", "\x1b[31m", "\x1b[33m", "\x1b[36m", "\x1b[1m", "\x1b[0m"} {
		coloured = strings.ReplaceAll(coloured, code, "")
	}

	if plain := mustRender(t, "human", fullReport(), render.Options{}); coloured != plain {
		t.Errorf("without its colours the output is\n%s\nwant\n%s", coloured, plain)
	}
}

func queryReport() model.Report {
	r := fullReport()
	r.Command, r.Query = "query", queryRule.Title
	r.Rules = []*model.Rule{queryRule}
	r.Findings = r.Findings[len(r.Findings)-1:]
	r.Warnings = nil
	return r
}

func TestHumanQueryHasAQueryHeaderNoFixLineAndNoSeverityCounts(t *testing.T) {
	want := "QUERY  gha-action:actions/*@<5\n" +
		"  confirmed  platform-infra:.github/workflows/plan.yml:14  gha-action actions/checkout v4  -\n" +
		"\n" +
		"1 finding (1 confirmed, 0 possible) in 2 repositories\n"

	if got := mustRender(t, "human", queryReport(), render.Options{}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestReasonIsShownToReadersOnlyWhenTheMatchIsPossible(t *testing.T) {
	const reason = "every version it can resolve to is selected"
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", File: "Dockerfile"})
	r.Findings[0].Reason = reason

	for _, outcome := range []version.Outcome{version.Confirmed, version.Possible} {
		r.Findings[0].Outcome = outcome
		for _, format := range []string{"human", "markdown", "json", "csv", "sarif"} {
			isForReaders := format == "human" || format == "markdown"
			want := !isForReaders || outcome == version.Possible
			if got := strings.Contains(mustRender(t, format, r, render.Options{}), reason); got != want {
				t.Errorf("%s, %s: reason shown = %v", format, outcome, got)
			}
		}
	}
}

func TestFeatureGateShowsItsValue(t *testing.T) {
	for value, want := range map[string]map[string]string{
		"true":      {"human": " k8s-feature-gate NodeSwap=true  ", "markdown": "| k8s-feature-gate `NodeSwap` | `true` |"},
		"":          {"human": " k8s-feature-gate NodeSwap -  ", "markdown": "| k8s-feature-gate `NodeSwap` | - |"},
		"\x1b##[x]": {"human": ` NodeSwap=\x1b##\x5bx]  `, "markdown": "| `\\x1b##\\x5bx]` |"},
	} {
		gate := model.NewGate("NodeSwap", value)
		gate.File = "kubelet.yaml"
		for format, text := range want {
			if got := mustRender(t, format, oneFinding(gate), render.Options{}); !strings.Contains(got, text) {
				t.Errorf("%s, value %q: got\n%s\nwant %s", format, value, got, text)
			}
		}
	}
}

func TestMarkdownQueryNamesTheExpressionInItsTitle(t *testing.T) {
	got := mustRender(t, "markdown", queryReport(), render.Options{})

	if !strings.HasPrefix(got, "# fleet-bom query: `gha-action:actions/*@<5`\n") {
		t.Errorf("got\n%s", got)
	}
}

func TestReportWithoutFindingsSaysWhatWasRead(t *testing.T) {
	r := model.Report{Command: "scan", Repos: []string{"api"}, Files: 1, Components: 12}

	for format, want := range map[string]string{
		"human":    "no findings in 1 repository (1 file, 12 components)\n",
		"markdown": "# fleet-bom scan\n\nno findings in 1 repository (1 file, 12 components)\n",
		"github":   "::notice::no findings in 1 repository (1 file, 12 components)\n",
	} {
		if got := mustRender(t, format, r, render.Options{}); got != want {
			t.Errorf("%s: got %q, want %q", format, got, want)
		}
	}
}

func TestCSVReadsBackWithOneRecordPerFinding(t *testing.T) {
	records, err := csv.NewReader(strings.NewReader(mustRender(t, "csv", fullReport(), render.Options{}))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1+len(fullReport().Findings) {
		t.Errorf("%d records", len(records))
	}
	const header = "rule_id,severity,category,match,repo,file,line,kind,name,version,raw,via,source,owners,note,reason,title,remediation"
	if got := strings.Join(records[0], ","); got != header {
		t.Errorf("header = %s", got)
	}
}

func TestGithubCommandFollowsTheSeverity(t *testing.T) {
	for severity, want := range map[model.Severity]string{
		model.SeverityCritical: "::error ", model.SeverityHigh: "::error ",
		model.SeverityMedium: "::warning ", "": "::warning ", model.SeverityLow: "::notice ",
	} {
		r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", File: "Dockerfile"})
		r.Findings[0].Severity = severity

		if got := mustRender(t, "github", r, render.Options{}); !strings.HasPrefix(got, want) {
			t.Errorf("severity %q: %s", severity, got)
		}
	}
}

func TestRuleListMatchesItsGolden(t *testing.T) {
	for format, name := range map[string]string{"human": "rules.txt", "json": "rules.json"} {
		var out bytes.Buffer
		if err := render.Rules(&out, format, []*model.Rule{chartRule, eksRule, nodeRule}, "2026-12-19"); err != nil {
			t.Fatal(err)
		}
		checkGolden(t, name, out.String())
	}
}

func TestEmptyRuleListIsAnEmptyJSONArray(t *testing.T) {
	var out bytes.Buffer
	if err := render.Rules(&out, "json", nil, "2026-12-19"); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), `"rules": []`) {
		t.Errorf("got %s", out.String())
	}
}

func TestRuleListRejectsOtherFormats(t *testing.T) {
	if err := render.Rules(&bytes.Buffer{}, "sarif", nil, "2026-12-19"); err == nil {
		t.Error("no error")
	}
}
