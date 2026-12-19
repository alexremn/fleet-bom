// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"encoding/json"

	"github.com/alexremn/fleet-bom/internal/model"
)

// schemaVersion of the JSON output; fields are only ever added within one.
const schemaVersion = 1

type jsonReport struct {
	SchemaVersion int           `json:"schema_version"`
	Tool          jsonTool      `json:"tool"`
	Command       string        `json:"command"`
	Query         string        `json:"query,omitempty"`
	Summary       jsonSummary   `json:"summary"`
	Findings      []jsonFinding `json:"findings"`
	Warnings      []jsonWarning `json:"warnings"`
	Notes         []jsonWarning `json:"notes"`
}

type jsonTool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type jsonSummary struct {
	Repos      int            `json:"repos"`
	Files      int            `json:"files"`
	Components int            `json:"components"`
	Findings   int            `json:"findings"`
	Confirmed  int            `json:"confirmed"`
	Possible   int            `json:"possible"`
	BySeverity jsonSeverities `json:"by_severity"`
	Complete   bool           `json:"complete"`
}

type jsonSeverities struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
}

type jsonFinding struct {
	RuleID      string         `json:"rule_id"`
	Title       string         `json:"title"`
	Severity    model.Severity `json:"severity"`
	Category    model.Category `json:"category"`
	Match       string         `json:"match"`
	Reason      string         `json:"reason"`
	Note        string         `json:"note"`
	Repo        string         `json:"repo"`
	File        string         `json:"file"`
	Line        int            `json:"line"`
	Kind        model.Kind     `json:"kind"`
	Name        string         `json:"name"`
	Qualified   string         `json:"qualified"`
	Version     string         `json:"version"`
	Raw         string         `json:"raw"`
	Via         string         `json:"via"`
	Source      string         `json:"source"`
	Owners      []string       `json:"owners"`
	Remediation string         `json:"remediation"`
	References  []string       `json:"references"`
}

type jsonWarning struct {
	Code    string `json:"code"`
	Repo    string `json:"repo"`
	File    string `json:"file"`
	Line    int    `json:"line"` // 0 when not known
	Message string `json:"message"`
}

func writeJSON(out *bytes.Buffer, r model.Report) error {
	confirmed, possible := countOutcomes(r.Findings)
	warnings, notes := splitWarnings(r.Warnings)
	report := jsonReport{
		SchemaVersion: schemaVersion,
		Tool:          jsonTool{Name: toolName, Version: r.ToolVersion},
		Command:       r.Command,
		Query:         r.Query,
		Summary: jsonSummary{
			Repos: len(r.Repos), Files: r.Files, Components: r.Components,
			Findings: len(r.Findings), Confirmed: confirmed, Possible: possible,
			BySeverity: jsonSeverities{
				Critical: countSeverity(r.Findings, model.SeverityCritical),
				High:     countSeverity(r.Findings, model.SeverityHigh),
				Medium:   countSeverity(r.Findings, model.SeverityMedium),
				Low:      countSeverity(r.Findings, model.SeverityLow),
			},
			Complete: r.Complete(),
		},
		Findings: make([]jsonFinding, len(r.Findings)),
		Warnings: jsonWarnings(warnings),
		Notes:    jsonWarnings(notes),
	}
	for i, f := range r.Findings {
		report.Findings[i] = newJSONFinding(f)
	}
	return encodeJSON(out, report)
}

func newJSONFinding(f model.Finding) jsonFinding {
	c := f.Component
	return jsonFinding{
		RuleID: f.Rule.ID, Title: f.Rule.Title, Severity: f.Severity, Category: f.Rule.Category,
		Match: f.Outcome.String(), Reason: f.Reason, Note: f.Note,
		Repo: c.Repo, File: c.File, Line: c.Line,
		Kind: c.Kind, Name: c.Name, Qualified: c.Qualified, Version: c.Version,
		Raw: c.Raw, Via: c.Via, Source: c.Source, Owners: notNil(c.Owners),
		Remediation: f.Rule.Remediation, References: notNil(f.Rule.References),
	}
}

func jsonWarnings(warnings []model.Warning) []jsonWarning {
	all := make([]jsonWarning, len(warnings))
	for i, w := range warnings {
		all[i] = jsonWarning(w)
	}
	return all
}

// notNil makes an empty list encode as [] and not as null.
func notNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func encodeJSON(out *bytes.Buffer, v any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}
