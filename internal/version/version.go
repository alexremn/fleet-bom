// SPDX-License-Identifier: Apache-2.0

// Package version decides whether a declared version can be an affected one.
// It has no dependencies; every other package builds on it.
package version

import (
	"fmt"
	"strings"
)

// Dialect selects the range syntax of a manifest.
type Dialect int

const (
	// Semver is npm-style: "~1.2" means >=1.2.0 <1.3.0. Used for everything
	// that is not Composer (npm, Poetry, Terraform, PEP 440, GitHub Actions).
	Semver Dialect = iota
	// Composer is PHP Composer: "~1.2" means >=1.2.0 <2.0.0, "|" is OR.
	Composer
)

// Outcome is the three-valued result of matching a Spec against a Constraint.
type Outcome int

// The outcomes, from weakest to strongest.
const (
	NoMatch   Outcome = iota // the declared versions and the constraint are disjoint
	Possible                 // they overlap, or the declared version is unknown
	Confirmed                // every version the declaration can resolve to is inside the constraint
)

// String returns "none", "possible" or "confirmed".
func (o Outcome) String() string {
	switch o {
	case Possible:
		return "possible"
	case Confirmed:
		return "confirmed"
	}
	return "none"
}

const (
	reasonNone       = "no version given"
	reasonUnresolved = "not resolved statically"
)

// Spec is the set of versions a declaration can resolve to. The zero Spec is
// unknown (matches every constraint as Possible).
type Spec struct {
	raw    string
	known  bool
	set    []interval
	reason string

	// releasesOnly marks a range of a manifest that names no prerelease. The
	// package manager then never picks one (npm/node-semver, "Prerelease Tags").
	releasesOnly bool
}

// ParseSpec parses a version or range as written in a manifest ("26.1.0",
// "26", "26.x", ">=20 <27", "^8.2", "~> 5.80", ">=3.11,<3.13", "lts/*", "lts/jod").
// It never fails: anything it cannot read becomes an unknown Spec whose
// Reason says why.
func ParseSpec(raw string, d Dialect) Spec {
	text := strings.TrimSpace(raw)
	if major, ok := nodeLine(text); ok {
		text = major
	}
	switch {
	case text == "":
		return Unknown(reasonNone)
	case isTemplated(text):
		return Unknown(reasonUnresolved)
	case isAlias(text):
		return Unknown(quote(text) + " is an alias, not a pinned version")
	}
	groups, err := grammar{composer: d == Composer, declared: true}.parseGroups(text)
	var set []interval
	for _, group := range groups {
		set = append(set, group...)
	}
	// In the grammar "-" starts a prerelease or stands in build metadata; taking
	// the latter for a prerelease as well only makes the result wider.
	releasesOnly := !strings.Contains(text, "-")
	set = normalize(set)
	// A declaration that can resolve to nothing is a mistake, not a clean one.
	if err != nil || len(set) == 0 || (releasesOnly && !hasRelease(set)) {
		return Unknown("unrecognised version " + quote(text))
	}
	return Spec{raw: text, known: true, set: set, releasesOnly: releasesOnly}
}

// isTemplated reports whether text holds an expression or the placeholder for
// an unresolved part (model.Unknown).
func isTemplated(text string) bool {
	return strings.Contains(text, "\uFFFD") || strings.Contains(text, "${") || strings.Contains(text, "{{")
}

func isAlias(text string) bool {
	switch lower := strings.ToLower(text); lower {
	case "latest", "stable", "oldstable", "current", "node", "system", "nightly", "highest", "lowest", "lts":
		return true
	default:
		return strings.HasPrefix(lower, "lts/")
	}
}

// Unknown returns an unknown Spec carrying the reason shown to the user.
func Unknown(reason string) Spec { return Spec{reason: reason} }

// Known reports whether the Spec is a parsed version or range.
func (s Spec) Known() bool { return s.known }

// Exact reports whether the Spec is a single version.
func (s Spec) Exact() bool {
	return len(s.set) == 1 && s.set[0].hi != nil && compare(*s.set[0].hi, s.set[0].lo.next()) == 0
}

// Reason explains an unknown Spec ("no tag (defaults to latest)"); "" if known.
func (s Spec) Reason() string { return s.reason }

// Constraint is the set of versions a rule or query selects. The zero
// Constraint selects every version.
type Constraint struct {
	raw string
	set []interval
}

// ParseConstraint parses a rule constraint. It is strict: an error names the
// offending token. An alternative that can select nothing (">=27 <26") is an
// error too: such a rule would report every component as clean.
func ParseConstraint(raw string) (Constraint, error) {
	groups, err := grammar{}.parseGroups(raw)
	if err != nil {
		return Constraint{}, err
	}
	var set []interval
	for _, group := range groups {
		if len(group) == 0 {
			return Constraint{}, fmt.Errorf("%s selects no version", quote(raw))
		}
		set = append(set, group...)
	}
	return Constraint{raw: raw, set: normalize(set)}, nil
}

// IsZero reports whether the constraint was left empty (selects everything).
func (c Constraint) IsZero() bool { return c.raw == "" }

// String returns the constraint as written.
func (c Constraint) String() string { return c.raw }

// Result is the outcome of Match with a one-line reason ("" when exact).
type Result struct {
	Outcome Outcome
	Reason  string
}

// Match compares what a component declares with what a rule selects.
func Match(s Spec, c Constraint) Result {
	common := intersect(s.set, c.set)
	switch {
	case c.IsZero():
		return Result{Outcome: Confirmed}
	case !s.known && s.reason == "":
		return Result{Possible, "version unknown"}
	case !s.known:
		return Result{Possible, "version unknown: " + s.reason}
	case len(common) == 0 || (s.releasesOnly && !hasRelease(common)):
		return Result{Outcome: NoMatch}
	case !isSubset(s.set, c.set):
		return Result{Possible, quote(s.raw) + " can resolve to versions inside and outside the selected range"}
	case s.Exact():
		return Result{Outcome: Confirmed}
	}
	return Result{Confirmed, "every version " + quote(s.raw) + " can resolve to is selected"}
}
