// SPDX-License-Identifier: Apache-2.0

package model

import (
	"fmt"
	"slices"

	"github.com/alexremn/fleet-bom/internal/version"
)

// Severity of a rule or finding. The empty Severity belongs to ad-hoc queries.
type Severity string

const (
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// Severities lists the valid values in ascending order.
var Severities = []Severity{SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical}

// Rank is 1 for low up to 4 for critical, 0 for anything else.
func (s Severity) Rank() int {
	return slices.Index(Severities, s) + 1
}

// ParseSeverity accepts exactly the four lower-case values.
func ParseSeverity(s string) (Severity, error) {
	severity := Severity(s)
	if severity.Rank() == 0 {
		return "", fmt.Errorf("unknown severity %q; use low, medium, high or critical", s)
	}
	return severity, nil
}

// Category of a rule.
type Category string

// Categories lists the valid values.
var Categories = []Category{"cve", "deprecation", "feature-gate", "eol"}

// CatalogFile is one YAML file of rules.
type CatalogFile struct {
	SchemaVersion int    `yaml:"schema_version"`
	Rules         []Rule `yaml:"rules"`
}

// Rule is one advisory or deprecation.
type Rule struct {
	ID          string    `yaml:"id"`
	Title       string    `yaml:"title"`
	Severity    Severity  `yaml:"severity"`
	Category    Category  `yaml:"category"`
	Matchers    []Matcher `yaml:"matchers"`
	Remediation string    `yaml:"remediation"`
	References  []string  `yaml:"references"`

	Source string `yaml:"-"` // "embedded", the catalog path as given, or "query"
}

// Matcher selects components. A component matches when its kind equals Kind
// (or Kind is empty), one of Names matches its name, and its version can be
// inside Version (or Version is empty).
type Matcher struct {
	Kind     Kind     `yaml:"kind,omitempty"`
	Names    []string `yaml:"names"`
	Version  string   `yaml:"version,omitempty"`
	Severity Severity `yaml:"severity,omitempty"` // overrides the rule's severity
	Note     string   `yaml:"note,omitempty"`     // shown with the finding

	Constraint version.Constraint `yaml:"-"` // Version compiled by the catalog loader
}

// Finding is one component selected by one rule.
type Finding struct {
	Rule      *Rule
	Severity  Severity        // the matcher's severity, else the rule's
	Outcome   version.Outcome // Confirmed or Possible, never NoMatch
	Reason    string          // why it is only possible, or why it is confirmed without being exact
	Note      string          // the matcher's note
	Component Component
}

// Report is everything a renderer needs. All slices are sorted by the caller.
type Report struct {
	ToolVersion string
	Command     string  // "scan" or "query"
	Query       string  // the expression, for Command "query"
	Rules       []*Rule // the rules that were evaluated, by ID
	Repos       []string
	Files       int // files handed to extractors
	Components  int
	Findings    []Finding
	Warnings    []Warning
}

// Complete reports whether no warning is Incomplete.
func (r Report) Complete() bool {
	return !slices.ContainsFunc(r.Warnings, Warning.Incomplete)
}
