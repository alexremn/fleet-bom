// SPDX-License-Identifier: Apache-2.0

// Package render writes a report in one of the output formats.
package render

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// Formats lists the values of -o/--output.
var Formats = []string{"human", "json", "markdown", "csv", "sarif", "github"}

// Options control presentation only.
type Options struct {
	Color bool // ANSI colour, human format only
}

const toolName = "fleet-bom"

// Render writes the report; an unknown format is an error.
func Render(w io.Writer, format string, r model.Report, opts Options) error {
	var out bytes.Buffer
	var err error
	switch format {
	case "human":
		writeHuman(&out, r, opts)
	case "json":
		err = writeJSON(&out, r)
	case "markdown":
		writeMarkdown(&out, r)
	case "csv":
		err = writeCSV(&out, r)
	case "sarif":
		err = writeSARIF(&out, r)
	case "github":
		writeGithub(&out, r)
	default:
		return fmt.Errorf("unknown output format %q; use one of: %s", format, strings.Join(Formats, ", "))
	}
	if err != nil {
		return fmt.Errorf("%s output: %w", format, err)
	}
	_, err = w.Write(out.Bytes())
	return err
}

// group is a run of findings with one rule and one severity. A rule whose
// matchers have different severities gives one group for each.
type group struct {
	rule     *model.Rule
	severity model.Severity
	findings []model.Finding
}

// groups relies on the order of model.SortFindings.
func groups(findings []model.Finding) []group {
	var all []group
	for _, f := range findings {
		if n := len(all); n == 0 || all[n-1].rule.ID != f.Rule.ID || all[n-1].severity != f.Severity {
			all = append(all, group{rule: f.Rule, severity: f.Severity})
		}
		last := &all[len(all)-1]
		last.findings = append(last.findings, f)
	}
	return all
}

func countOutcomes(findings []model.Finding) (confirmed, possible int) {
	for _, f := range findings {
		if f.Outcome == version.Confirmed {
			confirmed++
		} else {
			possible++
		}
	}
	return confirmed, possible
}

func countSeverity(findings []model.Finding, severity model.Severity) int {
	n := 0
	for _, f := range findings {
		if f.Severity == severity {
			n++
		}
	}
	return n
}

// summaryLine closes the human report, opens the markdown one and is the
// notice of the github format.
func summaryLine(r model.Report) string {
	repos := Plural(len(r.Repos), "repository", "repositories")
	if len(r.Findings) == 0 {
		return fmt.Sprintf("no findings in %s (%s, %s)", repos,
			Plural(r.Files, "file", "files"), Plural(r.Components, "component", "components"))
	}
	confirmed, possible := countOutcomes(r.Findings)
	line := fmt.Sprintf("%s (%d confirmed, %d possible) in %s",
		Plural(len(r.Findings), "finding", "findings"), confirmed, possible, repos)
	if countSeverity(r.Findings, "") == len(r.Findings) {
		return line // an ad-hoc query has no severity
	}
	return fmt.Sprintf("%s: %d critical, %d high, %d medium, %d low", line,
		countSeverity(r.Findings, model.SeverityCritical), countSeverity(r.Findings, model.SeverityHigh),
		countSeverity(r.Findings, model.SeverityMedium), countSeverity(r.Findings, model.SeverityLow))
}

// incompleteLine goes with every summary of a scan that did not read all of its
// input: "no findings" alone would say that the repositories are clean.
func incompleteLine(r model.Report) string {
	warnings, _ := splitWarnings(r.Warnings)
	if len(warnings) == 0 {
		return ""
	}
	return fmt.Sprintf("SCAN INCOMPLETE: %s, see the warnings", Plural(len(warnings), "problem", "problems"))
}

// Plural is "1 file" or "2 files".
func Plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// location is repo:file:line without the parts that are not known.
func location(repo, file string, line int) string {
	parts := nonEmpty(repo, file)
	if line > 0 {
		parts = append(parts, strconv.Itoa(line))
	}
	return strings.Join(parts, ":")
}

// describe is the one-sentence text of a finding in sarif and github.
func describe(f model.Finding) string {
	c := f.Component
	text := fmt.Sprintf("%s matches %s (%s)",
		strings.Join(nonEmpty(string(c.Kind), c.Name, c.Version), " "), f.Rule.ID, f.Outcome)
	return strings.Join(nonEmpty(text, f.Note, f.Reason), "; ")
}

// gateValue is what a feature gate is set to. A gate has no version; its Raw is
// "Name=value", or the name alone when the value is not known.
func gateValue(c model.Component) string {
	if c.Kind != model.KindFeatureGate {
		return ""
	}
	_, value, _ := strings.Cut(c.Raw, "=")
	return value
}

// readerReason is the reason in the formats people read: for a confirmed
// finding it only repeats what "confirmed" says.
func readerReason(f model.Finding) string {
	if f.Outcome == version.Confirmed {
		return ""
	}
	return f.Reason
}

func nonEmpty(values ...string) []string {
	var kept []string
	for _, v := range values {
		if v != "" {
			kept = append(kept, v)
		}
	}
	return kept
}
