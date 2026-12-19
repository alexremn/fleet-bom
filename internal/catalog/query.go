// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

const queryID = "QUERY"

var (
	advisoryQuery   = regexp.MustCompile(`^[A-Z][A-Z0-9._-]*$`)
	advisoryPattern = regexp.MustCompile(`^[A-Z][A-Z0-9._*?-]*$`)
)

// ParseQuery turns a query expression into the rules to evaluate: the named
// advisory, or one synthetic rule with ID "QUERY".
func ParseQuery(expr string, rules []*model.Rule) ([]*model.Rule, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, errors.New(`empty query; give a component (for example "node@>=26") or an advisory ID`)
	}
	if !strings.ContainsAny(expr, ":@") {
		if rule := findRule(rules, expr); rule != nil && advisoryQuery.MatchString(expr) {
			return []*model.Rule{rule}, nil
		}
		if err := checkNotAdvisory(expr, rules); err != nil {
			return nil, err
		}
	}
	matcher, err := parseSelector(expr)
	if err != nil {
		return nil, err
	}
	return []*model.Rule{{ID: queryID, Title: expr, Matchers: []model.Matcher{matcher}, Source: "query"}}, nil
}

// checkNotAdvisory refuses an expression that is meant as an advisory ID but is
// not one. As a component name it would find nothing and read as clean.
func checkNotAdvisory(expr string, rules []*model.Rule) error {
	if advisoryQuery.MatchString(expr) {
		return fmt.Errorf("no advisory %q in the catalog; a component query is lower case "+
			`(for example "node@>=26") or has a kind prefix%s`, expr, didYouMean(rules, expr))
	}
	if cveID.MatchString(expr) {
		return fmt.Errorf("no advisory %q in the catalog; query the affected component instead "+
			`(for example "node@>=26")%s`, expr, didYouMean(rules, expr))
	}
	if advisoryPattern.MatchString(expr) {
		return fmt.Errorf("%q: an advisory ID takes no wildcard, and a component query is lower case", expr)
	}
	ids := similarIDs(rules, expr)
	bad := checkName("", expr)
	isMissingAt := indexInvalid(expr) >= 0 && bad.ver != "" // "node >=26"
	if len(ids) == 0 || isMissingAt {
		return nil
	}
	text := fmt.Sprintf("%q is not an advisory ID; did you mean %s?", expr, strings.Join(ids, " or "))
	switch {
	case bad == nil:
		text += " For a component of that name type " + expr + "@*"
	case checkName(model.KindImage, expr) == nil:
		text += " For an image of that name type " + selector(model.KindImage, expr) + "."
	}
	if bad != nil && bad.ver != "" {
		text += " For a version " + versionHint("", bad)
	}
	return errors.New(text)
}

// parseSelector reads [kind ":"] name ["@" constraint].
func parseSelector(expr string) (model.Matcher, error) {
	head, constraint, hasConstraint := strings.Cut(expr, "@")
	constraint = strings.TrimSpace(constraint)
	head = strings.TrimSpace(head)

	var kind model.Kind
	name := head
	if prefix, rest, found := strings.Cut(head, ":"); found {
		kind = model.Kind(strings.ToLower(strings.TrimSpace(prefix)))
		if !slices.Contains(model.Kinds, kind) {
			err := unknownKind(prefix)
			if bad := checkName("", head); bad != nil && bad.ver != "" && !hasConstraint {
				err = fmt.Errorf("%w; or %s", err, versionHint("", bad))
			}
			return model.Matcher{}, err
		}
		name = strings.TrimSpace(rest)
	}
	if bad := checkName(kind, name); bad != nil {
		return model.Matcher{}, nameError(kind, name, constraint, bad)
	}
	matcher := model.Matcher{Kind: kind, Names: []string{name}, Version: constraint}
	if !hasConstraint {
		return matcher, nil
	}
	if constraint == "" {
		return model.Matcher{}, fmt.Errorf(`nothing after "@" in %q; quote the expression, `+
			`because the shell reads < and > as redirections: '%s@>=1.2'`, expr, head)
	}
	compiled, err := compileConstraint(kind, constraint)
	if err != nil {
		return model.Matcher{}, fmt.Errorf("query %q: %w", expr, err)
	}
	matcher.Constraint = compiled
	return matcher, nil
}

// nameError explains a bad name in terms of the query language.
func nameError(kind model.Kind, name, constraint string, bad *badName) error {
	text := fmt.Sprintf("the name %q %s", name, bad.reason)
	switch {
	case bad.ver != "":
		if checkName(model.KindImage, name) == nil {
			text += "; for an image of that name type " + selector(model.KindImage, name)
		}
		text += "; " + versionHint(kind, bad)
	case bad.name != "":
		text += "; use " + selector(kind, bad.name)
		if _, err := compileConstraint(kind, constraint); err == nil {
			text += "@" + constraint
		}
	}
	return errors.New(text)
}

func versionHint(kind model.Kind, bad *badName) string {
	return `use "@" before the version: ` + selector(kind, bad.name) + "@" + bad.ver
}

func selector(kind model.Kind, name string) string {
	if kind == "" {
		return name
	}
	return string(kind) + ":" + name
}
