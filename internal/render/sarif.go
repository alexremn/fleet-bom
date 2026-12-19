// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool              sarifTool          `json:"tool"`
	AutomationDetails sarifID            `json:"automationDetails"`
	Invocations       []sarifInvocation  `json:"invocations"`
	Results           []sarifResult      `json:"results"`
	Properties        sarifRunProperties `json:"properties"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID                   string              `json:"id"`
	Name                 string              `json:"name"`
	ShortDescription     sarifMessage        `json:"shortDescription"`
	FullDescription      sarifMessage        `json:"fullDescription"`
	Help                 sarifMessage        `json:"help"`
	HelpURI              string              `json:"helpUri,omitempty"`
	DefaultConfiguration sarifConfiguration  `json:"defaultConfiguration"`
	Properties           sarifRuleProperties `json:"properties"`
}

type sarifConfiguration struct {
	Level string `json:"level"`
}

type sarifRuleProperties struct {
	Tags             []string `json:"tags"`
	SecuritySeverity string   `json:"security-severity,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifID struct {
	ID string `json:"id"`
}

type sarifRunProperties struct {
	Repository string `json:"repository,omitempty"`
}

type sarifInvocation struct {
	ExecutionSuccessful        bool                `json:"executionSuccessful"`
	ToolExecutionNotifications []sarifNotification `json:"toolExecutionNotifications,omitempty"`
}

type sarifNotification struct {
	Level     string          `json:"level"`
	Message   sarifMessage    `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifResult struct {
	RuleID              string                `json:"ruleId"`
	RuleIndex           int                   `json:"ruleIndex"`
	Level               string                `json:"level"`
	Message             sarifMessage          `json:"message"`
	Locations           []sarifLocation       `json:"locations"`
	PartialFingerprints sarifFingerprints     `json:"partialFingerprints"`
	Properties          sarifResultProperties `json:"properties"`
}

type sarifFingerprints struct {
	PrimaryLocationLineHash string `json:"primaryLocationLineHash"`
}

type sarifResultProperties struct {
	Match   string     `json:"match"`
	Owners  []string   `json:"owners"`
	Kind    model.Kind `json:"kind"`
	Name    string     `json:"name"`
	Version string     `json:"version"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           *sarifRegion          `json:"region,omitempty"`
}

type sarifArtifactLocation struct {
	URI       string `json:"uri"`
	URIBaseID string `json:"uriBaseId"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
}

// writeSARIF writes one run per repository: paths are relative to one
// repository root, and a run without results closes the alerts that were fixed.
func writeSARIF(out *bytes.Buffer, r model.Report) error {
	rules := make([]sarifRule, len(r.Rules))
	for i, rule := range r.Rules {
		rules[i] = newSARIFRule(rule)
	}
	repos := r.Repos
	if len(repos) == 0 {
		repos = []string{""}
	}
	log := sarifLog{Schema: "https://json.schemastore.org/sarif-2.1.0.json", Version: "2.1.0"}
	for i, repo := range repos {
		notifications := sarifNotifications(r, repo, i == 0)
		log.Runs = append(log.Runs, sarifRun{
			Tool: sarifTool{Driver: sarifDriver{
				Name: toolName, Version: r.ToolVersion,
				InformationURI: "https://github.com/alexremn/fleet-bom", Rules: rules,
			}},
			AutomationDetails: sarifID{ID: automationID(repo)},
			Invocations: []sarifInvocation{{
				ExecutionSuccessful: len(notifications) == 0, ToolExecutionNotifications: notifications,
			}},
			Results:    sarifResults(r, repo),
			Properties: sarifRunProperties{Repository: repo},
		})
	}
	return encodeJSON(out, log)
}

// automationID ends with a slash, which makes all of it the category: GitHub
// rejects a file in which two runs of one tool share a category.
func automationID(repo string) string {
	return strings.Join(nonEmpty(toolName, repo), "/") + "/"
}

func sarifLevel(severity model.Severity) string {
	switch severity {
	case model.SeverityCritical, model.SeverityHigh:
		return "error"
	case model.SeverityLow:
		return "note"
	default:
		return "warning"
	}
}

var securitySeverities = map[model.Severity]string{
	model.SeverityCritical: "9.5", // GitHub: "over 9.0 is critical"
	model.SeverityHigh:     "7.0",
	model.SeverityMedium:   "4.0",
	model.SeverityLow:      "1.0",
}

func newSARIFRule(r *model.Rule) sarifRule {
	// Code scanning does not accept an empty help text; a query has no other text.
	help := nonEmpty(strings.TrimSpace(r.Remediation), strings.Join(r.References, "\n"))
	if len(help) == 0 {
		help = []string{r.Title}
	}
	rule := sarifRule{
		ID:                   r.ID,
		Name:                 r.ID,
		ShortDescription:     sarifMessage{r.Title},
		FullDescription:      sarifMessage{r.Title},
		Help:                 sarifMessage{strings.Join(help, "\n")},
		DefaultConfiguration: sarifConfiguration{sarifLevel(r.Severity)},
		Properties:           sarifRuleProperties{Tags: notNil(nonEmpty(string(r.Category)))},
	}
	if len(r.References) > 0 {
		rule.HelpURI = r.References[0]
	}
	if r.Category == "cve" {
		rule.Properties.Tags = append(rule.Properties.Tags, "security")
		rule.Properties.SecuritySeverity = securitySeverities[r.Severity]
	}
	return rule
}

func sarifResults(r model.Report, repo string) []sarifResult {
	results := []sarifResult{}
	seen := map[string]int{}
	for _, f := range r.Findings {
		c := f.Component
		if c.Repo != repo {
			continue
		}
		hash := fingerprint(f)
		seen[hash]++
		results = append(results, sarifResult{
			RuleID:              f.Rule.ID,
			RuleIndex:           slices.IndexFunc(r.Rules, func(rule *model.Rule) bool { return rule.ID == f.Rule.ID }),
			Level:               sarifLevel(f.Severity),
			Message:             sarifMessage{sarifText.Replace(describe(f))},
			Locations:           sarifLocations(c.File, c.Line),
			PartialFingerprints: sarifFingerprints{fmt.Sprintf("%s:%d", hash, seen[hash])},
			Properties: sarifResultProperties{
				Match: f.Outcome.String(), Owners: notNil(c.Owners), Kind: c.Kind, Name: c.Name, Version: c.Version,
			},
		})
	}
	return results
}

// fingerprint leaves the line out, so that an alert survives lines added above it.
func fingerprint(f model.Finding) string {
	c := f.Component
	sum := sha256.Sum256([]byte(strings.Join([]string{f.Rule.ID, c.File, string(c.Kind), c.Name, c.Version}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// sarifNotifications returns the incomplete warnings of a repository. A
// repository that could not be read has no run; the first run names it.
func sarifNotifications(r model.Report, repo string, isFirst bool) []sarifNotification {
	var all []sarifNotification
	warnings, _ := splitWarnings(r.Warnings)
	for _, w := range warnings {
		text, locations := w.Message, sarifLocations(w.File, w.Line)
		if w.Repo != repo {
			if !isFirst || slices.Contains(r.Repos, w.Repo) {
				continue
			}
			text, locations = strings.Join(nonEmpty(location(w.Repo, w.File, w.Line), text), ": "), nil
		}
		all = append(all, sarifNotification{
			Level: "warning", Message: sarifMessage{sarifText.Replace(text)}, Locations: locations,
		})
	}
	return all
}

func sarifLocations(file string, line int) []sarifLocation {
	if file == "" {
		return nil
	}
	where := sarifPhysicalLocation{
		ArtifactLocation: sarifArtifactLocation{URI: relativeURI(file), URIBaseID: "%SRCROOT%"},
	}
	if line > 0 {
		where.Region = &sarifRegion{StartLine: line}
	}
	return []sarifLocation{{PhysicalLocation: where}}
}
