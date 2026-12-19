// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

const maxTitle = 200

var (
	idPattern = regexp.MustCompile(`^[A-Z][A-Z0-9._-]{1,63}$`)

	errRequired = errors.New("is required")
	errNone     = errors.New("at least one is required")
)

// validateRule checks one rule and compiles its constraints. Each error starts
// with the field.
func validateRule(r *model.Rule) []error {
	var errs []error
	check := func(field string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", field, err))
		}
	}
	if !idPattern.MatchString(r.ID) {
		check("id", fmt.Errorf("%q must have 2 to 64 characters, A-Z, 0-9, \".\", \"_\" and \"-\", and start with a letter", r.ID))
	}
	check("title", checkTitle(r.Title))
	_, err := model.ParseSeverity(string(r.Severity))
	check("severity", err)
	if !slices.Contains(model.Categories, r.Category) {
		check("category", fmt.Errorf("unknown category %q; use cve, deprecation, feature-gate or eol", r.Category))
	}
	if len(r.Matchers) == 0 {
		check("matchers", errNone)
	}
	for i := range r.Matchers {
		for _, err := range validateMatcher(&r.Matchers[i]) {
			check(fmt.Sprintf("matchers[%d]", i), err)
		}
	}
	if strings.TrimSpace(r.Remediation) == "" {
		check("remediation", errRequired)
	}
	if len(r.References) == 0 {
		check("references", errNone)
	}
	for i, reference := range r.References {
		check(fmt.Sprintf("references[%d]", i), checkURL(reference))
	}
	return errs
}

func validateMatcher(m *model.Matcher) []error {
	var errs []error
	if m.Kind != "" && !slices.Contains(model.Kinds, m.Kind) {
		errs = append(errs, fmt.Errorf("kind: %w", unknownKind(string(m.Kind))))
	}
	if len(m.Names) == 0 {
		errs = append(errs, fmt.Errorf("names: %w", errNone))
	}
	for i, name := range m.Names {
		if bad := checkName(m.Kind, name); bad != nil {
			errs = append(errs, fmt.Errorf("names[%d]: %s", i, bad.inCatalog(name)))
		}
	}
	if m.Version != "" {
		constraint, err := compileConstraint(m.Kind, m.Version)
		if err != nil {
			errs = append(errs, fmt.Errorf("version: %w", err))
		}
		m.Constraint = constraint
	}
	if m.Severity != "" {
		if _, err := model.ParseSeverity(string(m.Severity)); err != nil {
			errs = append(errs, fmt.Errorf("severity: %w", err))
		}
	}
	if m.Note != "" {
		if err := checkLine(m.Note); err != nil {
			errs = append(errs, fmt.Errorf("note: %w", err))
		}
	}
	return errs
}

func checkTitle(title string) error {
	if err := checkLine(title); err != nil {
		return err
	}
	if utf8.RuneCountInString(title) > maxTitle {
		return fmt.Errorf("is longer than %d characters", maxTitle)
	}
	return nil
}

func checkLine(text string) error {
	if strings.TrimSpace(text) == "" {
		return errRequired
	}
	if strings.ContainsFunc(text, unicode.IsControl) {
		return errors.New("must be one line without control characters")
	}
	return nil
}

func checkURL(text string) error {
	u, err := url.Parse(text)
	isWeb := err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
	if !isWeb || strings.ContainsFunc(text, unicode.IsSpace) {
		return fmt.Errorf("%q is not an absolute http or https URL", text)
	}
	return nil
}

func unknownKind(kind string) error {
	var kinds []string
	for _, k := range model.Kinds {
		kinds = append(kinds, string(k))
	}
	return fmt.Errorf("unknown kind %q; kinds are: %s", kind, strings.Join(kinds, ", "))
}

// takesVersion is false for the kinds that are matched by name alone.
func takesVersion(kind model.Kind) bool {
	return kind != model.KindFeatureGate && kind != model.KindAPI
}

// compileConstraint is version.ParseConstraint plus one trap: in an image tag
// "26.1.0-alpine" is 26.1.0, in a constraint it would be a prerelease that no
// component has, and everything would look clean.
func compileConstraint(kind model.Kind, text string) (version.Constraint, error) {
	if !takesVersion(kind) {
		return version.Constraint{}, fmt.Errorf("%s takes no version", kind)
	}
	for _, token := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n,|", r) }) {
		token = strings.TrimLeft(token, "=!<>~^")
		if core, isVariant := cutVariant(token); isVariant {
			return version.Constraint{}, fmt.Errorf("%q: %q names a variant, not a version; write %s",
				token, token[len(core):], core)
		}
	}
	return version.ParseConstraint(text)
}

// cutVariant removes the suffix of a tag when version.ParseTag ignores it.
// "-0" is kept: it is how a constraint names the first prerelease.
func cutVariant(token string) (core string, isVariant bool) {
	core, suffix, found := strings.Cut(token, "-")
	if first, _, _ := strings.Cut(suffix, "."); !found || first == "0" {
		return token, false
	}
	constraint, err := version.ParseConstraint(core)
	if err != nil || version.Match(version.ParseTag(token), constraint).Outcome != version.Confirmed {
		return token, false
	}
	return core, true
}
