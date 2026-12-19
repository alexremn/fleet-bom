// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
)

func TestIncompleteScanWithoutFindingsIsNeverReportedAsClean(t *testing.T) {
	const nothing = "no findings in 1 repository (3 files, 0 components)"
	r := model.Report{
		Command: "scan", Repos: []string{"api"}, Files: 3,
		Warnings: []model.Warning{
			{Code: model.WarnParse, Repo: "api", File: "a.yaml", Line: 2, Message: "bad"},
			{Code: model.NoteUnresolved, Repo: "api", File: "b.yaml", Line: 2, Message: "unknown"},
			{Code: model.WarnRead, Repo: "api", File: "c.yaml", Message: "denied"},
		},
	}
	for format, want := range map[string]string{
		"human":    nothing + "\nSCAN INCOMPLETE: 2 problems, see the warnings\n",
		"markdown": "# fleet-bom scan\n\n" + nothing + "\n\n**SCAN INCOMPLETE: 2 problems, see the warnings**\n\n## Warnings\n",
		"github":   "::warning::" + nothing + "; SCAN INCOMPLETE: 2 problems, see the warnings\n",
	} {
		if got := mustRender(t, format, r, render.Options{}); !strings.HasPrefix(got, want) {
			t.Errorf("%s: got\n%s\nwant\n%s", format, got, want)
		}
	}
}

func TestNotesAloneDoNotMakeAScanIncomplete(t *testing.T) {
	r := model.Report{Command: "scan", Warnings: []model.Warning{{Code: model.NoteFallback, Repo: "api", Message: "x"}}}
	for _, format := range []string{"human", "markdown", "github"} {
		if got := mustRender(t, format, r, render.Options{}); strings.Contains(got, "INCOMPLETE") {
			t.Errorf("%s: %s", format, got)
		}
	}
}

func TestMarkdownCatalogTextCannotNotifyAnyone(t *testing.T) {
	for text, want := range map[string]string{
		"ask @acme/platform-team. Or @jane, (@bob)": "ask `@acme/platform-team`. Or `@jane`, (`@bob`)",
		"mail sec_ops@example.com":                  `mail sec\_ops@example.com`,
		"use actions/checkout@v5":                   "use actions/checkout@v5",
		"see https://example.com/@jane/a_b.":        "see <https://example.com/@jane/a_b>.",
		"`@jane` and @@joe":                         "\\``@jane`\\` and @`@joe`",
	} {
		r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", File: "Dockerfile"})
		r.Findings[0].Rule = &model.Rule{ID: "X", Title: text, Severity: model.SeverityCritical, Remediation: text}
		r.Findings[0].Note = text

		got := mustRender(t, "markdown", r, render.Options{})

		for _, place := range []string{"## CRITICAL: X: " + want + "\n", "> " + want + "\n", "| - | " + want + " |\n"} {
			if !strings.Contains(got, place) {
				t.Errorf("got\n%s\nwant\n%s", got, place)
			}
		}
	}
}
