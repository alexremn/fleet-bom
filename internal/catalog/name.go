// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// badName says why no component can have a name, and what was probably meant.
// A name that can never match must not pass: the result would read as clean.
type badName struct {
	reason    string
	name, ver string // the correction; "" when there is none
}

func (b *badName) inCatalog(name string) string {
	text := fmt.Sprintf("%q %s", name, b.reason)
	if b.name != "" {
		text += fmt.Sprintf("; write names: [%q]", b.name)
	}
	if b.ver != "" {
		text += fmt.Sprintf(" and version: %q", b.ver)
		if checkName(model.KindImage, name) == nil {
			text += ", or kind: image for an image of that name"
		}
	}
	return text
}

var (
	characterClass = regexp.MustCompile(`\[[^\]]*\]`)
	apiVersion     = regexp.MustCompile(`^(?i:v\d+((alpha|beta)\d+)?)$`)
	// gluedVersion is a well-known name with a version behind it: node26, php-8.2.
	gluedVersion = regexp.MustCompile(`^(node|nodejs|python|php|go|golang|ruby|java|dotnet|eks|postgres|mysql)` +
		`[-_]?v?(\d+(?:\.(?:\d+|x|\*))*)$`)
)

const terraformRegistry = "registry.terraform.io/"

// checkName returns nil when name is a pattern that a component of the kind
// can match; the empty kind is any kind.
func checkName(kind model.Kind, name string) *badName {
	if name == "" {
		return &badName{reason: "is empty"}
	}
	if i := indexInvalid(name); i >= 0 {
		return splitName(kind, name, i)
	}
	if _, err := path.Match(name, ""); err != nil {
		return &badName{reason: "is not a valid pattern"}
	}
	if strings.Contains(name, "**") {
		return &badName{reason: `has "**", which is not supported; "*" stops at "/"`}
	}
	if strings.Contains("/"+name+"/", "//") {
		return &badName{reason: `has an empty part next to "/"`}
	}
	switch kind {
	case model.KindFeatureGate:
		if strings.ContainsAny(characterClass.ReplaceAllString(name, ""), "._/+-") {
			return &badName{reason: "is not a feature gate: they have letters and digits only"}
		}
	case model.KindAPI:
		return checkAPI(name)
	case model.KindAction:
		if !strings.Contains(name, "/") {
			return &badName{reason: `has no owner; actions are named "owner/name"`, name: "*/" + name}
		}
	case model.KindProvider:
		if short, found := strings.CutPrefix(strings.ToLower(name), terraformRegistry); found {
			return &badName{reason: "has the default registry, which is left out", name: short}
		}
		if !strings.Contains(name, "/") {
			return &badName{reason: `has no owner; providers are named like "hashicorp/aws"`, name: "*/" + name}
		}
	case model.KindImage, model.KindChart:
	default:
		if kind == "" && strings.Count(name, "/") == 1 && apiVersion.MatchString(path.Base(name)) {
			return checkAPI(name)
		}
		if m := gluedVersion.FindStringSubmatch(strings.ToLower(name)); m != nil && model.CanonicalName(name) == strings.ToLower(name) {
			return &badName{reason: "has the version in the name", name: model.CanonicalName(m[1]), ver: m[2]}
		}
	}
	return nil
}

// indexInvalid returns the position of the first character that neither a name
// nor a pattern has, or -1. "^" is valid only as "[^".
func indexInvalid(name string) int {
	for i, r := range name {
		isWord := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		isNegation := r == '^' && i > 0 && name[i-1] == '['
		if !isWord && !isNegation && !strings.ContainsRune(`._-/+*?[]\`, r) {
			return i
		}
	}
	return -1
}

// splitName handles a name with an invalid character at i. It is usually a
// version that is not separated by "@": "node:26", "node >=26", "node>=26".
func splitName(kind model.Kind, name string, i int) *badName {
	bad := &badName{reason: fmt.Sprintf("has %q, which no name contains", []rune(name[i:])[0])}
	base, rest := name[:i], strings.TrimSpace(name[i:])
	rest, hasColon := strings.CutPrefix(strings.TrimPrefix(rest, "@"), ":")
	if _, repository, isPort := strings.Cut(rest, "/"); hasColon && isPort {
		// "localhost:5000/team/app": the path alone finds the image.
		inner := checkName(kind, repository)
		if inner == nil {
			bad.name = repository
		} else if inner.ver != "" {
			bad.name, bad.ver = inner.name, inner.ver
		}
		return bad
	}
	if checkName(kind, base) != nil {
		return bad
	}
	if core, isVariant := cutVariant(rest); isVariant {
		rest = core
	}
	if _, err := compileConstraint(kind, rest); err == nil {
		bad.name, bad.ver = base, rest
	} else if hasColon || !takesVersion(kind) {
		bad.name = base
	}
	return bad
}

// checkAPI checks a pattern against the two forms a manifest can have:
// "v1/Pod" and "policy/v1beta1/PodDisruptionBudget".
func checkAPI(name string) *badName {
	parts := strings.Split(name, "/")
	last := parts[len(parts)-1]
	switch {
	case apiVersion.MatchString(last):
		return &badName{reason: "has no Kubernetes kind after the API version", name: name + "/*"}
	case len(parts) == 1:
		return &badName{reason: `has no API version (a core kind is written "v1/Pod")`, name: "*/*/" + name}
	case len(parts) == 2:
		isCore, _ := path.Match(strings.ToLower(parts[0]), "v1") // the pattern is valid, see checkName
		if !isCore || parts[0] == "*" {
			return &badName{reason: `has two parts, which only core kinds such as "v1/Pod" have`,
				name: parts[0] + "/*/" + last}
		}
	case len(parts) > 3:
		return &badName{reason: `has more parts than "group/version/Kind"`}
	}
	return nil
}
