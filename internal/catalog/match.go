// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"path"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// Match evaluates every rule against every component. A component yields at
// most one finding per rule. The result is sorted.
func Match(rules []*model.Rule, comps []model.Component) []model.Finding {
	names := make([]identity, len(comps))
	for i, c := range comps {
		names[i] = identify(c)
	}
	var findings []model.Finding
	for _, rule := range rules {
		patterns := make([][]string, len(rule.Matchers))
		for i, matcher := range rule.Matchers {
			patterns[i] = lowered(matcher.Names)
		}
		for i, c := range comps {
			if finding, found := matchRule(rule, patterns, c, names[i]); found {
				findings = append(findings, finding)
			}
		}
	}
	return model.SortFindings(findings)
}

// matchRule returns the finding of the matcher with the strongest outcome, the
// first one on a tie. The outcome of an assumed component is weakened afterwards.
func matchRule(rule *model.Rule, patterns [][]string, c model.Component, id identity) (model.Finding, bool) {
	best := model.Finding{Rule: rule, Component: c}
	for i, matcher := range rule.Matchers {
		if matcher.Kind != "" && matcher.Kind != c.Kind {
			continue
		}
		var doubt string
		if !matchesName(patterns[i], c.Kind, id.names) {
			if !id.mayMatch(patterns[i]) {
				continue
			}
			doubt = notResolved
		}
		result := weakened(version.Match(c.Spec, matcher.Constraint), doubt)
		if result.Outcome <= best.Outcome {
			continue
		}
		best.Outcome, best.Reason, best.Note = result.Outcome, result.Reason, matcher.Note
		best.Severity = rule.Severity
		if matcher.Severity != "" {
			best.Severity = matcher.Severity
		}
	}
	result := weakened(version.Result{Outcome: best.Outcome, Reason: best.Reason}, c.Assumed)
	best.Outcome, best.Reason = result.Outcome, result.Reason
	return best, best.Outcome != version.NoMatch
}

// weakened is the result for a component whose identity is in doubt; an empty
// doubt is none.
func weakened(r version.Result, doubt string) version.Result {
	switch {
	case doubt == "":
	case r.Outcome == version.Confirmed:
		r.Outcome, r.Reason = version.Possible, doubt
	case r.Outcome == version.Possible:
		r.Reason += "; " + doubt
	}
	return r
}

func lowered(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = strings.ToLower(name)
	}
	return out
}

// matchesName compares patterns and names that are both in lower case. The BOM
// has canonical runtime names, so "nodejs" and "golang" in a rule mean those.
func matchesName(patterns []string, kind model.Kind, names []string) bool {
	isRuntime := kind == model.KindRuntime || kind == model.KindImage || kind == model.KindActionRuntime
	for _, pattern := range patterns {
		canonical := pattern
		if isRuntime {
			canonical = model.CanonicalName(pattern)
		}
		for _, name := range names {
			// The only error is a bad pattern, which validation has refused.
			if ok, _ := path.Match(pattern, name); ok || name == canonical {
				return true
			}
		}
	}
	return false
}

// notResolved is why a pattern that says more than is known of an image may
// still name it.
const notResolved = "registry or path not resolved statically"

// identity is what a component goes by, in lower case.
type identity struct {
	names   []string
	partial string // the known end of an image path whose start is unknown, else ""
}

func identify(c model.Component) identity {
	if c.Hidden != "" {
		c = unhidden(c)
	}
	id := identity{names: candidates(c)}
	if c.Partial {
		id.partial = strings.ToLower(c.Qualified)
	}
	return id
}

// mayMatch reports whether a pattern ends in the known part of a path and says
// more in front of it, where the path is unknown.
func (id identity) mayMatch(patterns []string) bool {
	if id.partial == "" {
		return false
	}
	known := strings.Count(id.partial, "/") + 1
	// Docker reads "docker.io/node" as "docker.io/library/node".
	official, isOfficial := strings.CutPrefix(id.partial, "library/")
	for _, pattern := range patterns {
		if isOfficial {
			if ok, _ := path.Match(pattern, "docker.io/"+official); ok {
				return true
			}
		}
		parts := strings.Split(pattern, "/")
		if len(parts) <= known {
			continue
		}
		if ok, _ := path.Match(strings.Join(parts[len(parts)-known:], "/"), id.partial); ok {
			return true
		}
	}
	return false
}

// candidates returns the names of a component: its name and, for an image,
// every suffix of registry and path.
func candidates(c model.Component) []string {
	names := []string{strings.ToLower(c.Name)}
	if c.Kind != model.KindImage {
		return names
	}
	rest := strings.ToLower(c.Qualified)
	for strings.Contains(rest, "/") {
		names = append(names, rest)
		_, rest, _ = strings.Cut(rest, "/")
	}
	// Docker reads "node", "docker.io/node" and "docker.io/library/node" as one.
	if strings.EqualFold(c.Qualified, "docker.io/library/"+rest) {
		names = append(names, "docker.io/"+rest)
	} else if strings.EqualFold(c.Qualified, "docker.io/"+rest) {
		names = append(names, "library/"+rest, "docker.io/library/"+rest)
	}
	// The last segment as written ("nodejs22-debian12" is named node), unless
	// the image was renamed because that segment misleads (calico/node).
	if rest != "" && !strings.HasSuffix(names[0], "-"+rest) {
		names = append(names, rest)
	}
	return names
}

// unhidden is the component under its real name, for matching only.
func unhidden(c model.Component) model.Component {
	if c.Kind == model.KindImage {
		ref := c.Hidden
		if c.Partial {
			ref = model.Unknown + "/" + ref
		}
		if named, ok := model.NewImage(ref); ok {
			return named
		}
	}
	named := model.New(c.Kind, c.Hidden, "", version.Spec{})
	named.Qualified, named.Partial = c.Hidden, c.Partial
	return named
}
