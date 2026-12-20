// SPDX-License-Identifier: Apache-2.0

package model

import (
	"regexp"
	"strings"

	"github.com/alexremn/fleet-bom/internal/version"
)

// variantSuffixes are the only words that may follow a runtime in an image
// name: "node-slim" is Node.js, "node-exporter" is not.
const variantSuffixes = `(?:-(?:minimal|slim|alpine|runtime|debian\d+))`

var (
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9._/:\-` + Unknown + `]+$`)
	// versionedName is a repository that names its runtime's version:
	// nodejs22-debian12, nodejs-22-minimal, php-82, python3.12. A longer number
	// (node-1234) is not a version.
	versionedName = regexp.MustCompile(`^(nodejs|node|python|php|java)-?(\d{1,3}(?:\.\d+){0,2})` + variantSuffixes + `*$`)
	// variantName is a runtime name with variant suffixes: php-fpm-alpine.
	variantName = regexp.MustCompile(`^(node|nodejs|node\.js|python|php|php-fpm|php-cli|php-apache|java|go|golang)` + variantSuffixes + `+$`)
	// prefixedName is a name behind an unresolved registry: "${REGISTRY}node".
	prefixedName = regexp.MustCompile(`^` + Unknown + `([a-z0-9][^` + Unknown + `]*)$`)
	// unresolvedVariant is a tag of which only the variant is not known:
	// "24.1.0-${VARIANT}". After fewer numbers the variant could be more of them.
	unresolvedVariant = regexp.MustCompile(`^(v?\d+\.\d+\.\d+)-` + Unknown)
	// onlyHost is a host where a digest belongs: "token@ghcr.io" names no image.
	onlyHost      = regexp.MustCompile(`^(?:[\w-]+\.)+[a-zA-Z][a-zA-Z-]+(?::|$)`)
	lambdaPattern = regexp.MustCompile(`^(nodejs|python|java|dotnetcore|dotnet|go|ruby)(\d+(?:\.\d+)*)(?:[.-].*)?$`)
)

// namesakes are images whose last segment is the name of a runtime they are not.
var namesakes = map[string]string{
	"calico/node":  "calico-node",
	"kindest/node": "kind-node",
}

// NewImage parses an image reference. ok is false when the repository name is
// not a resolved, syntactically valid reference (then the caller records a
// NoteUnresolved warning instead).
func NewImage(ref string) (c Component, ok bool) {
	raw := strings.TrimSpace(ref)
	named, digest, _ := strings.Cut(withoutUserInfo(strings.TrimPrefix(raw, "docker://")), "@")
	repository, tag := cutTag(named)
	if !repositoryPattern.MatchString(repository) || onlyHost.MatchString(digest) {
		return Component{}, false
	}
	segments := strings.Split(strings.ToLower(repository), "/")
	for _, segment := range segments {
		if strings.Trim(segment, "._:-") == "" {
			return Component{}, false
		}
	}
	qualified := qualify(segments)
	last := segments[len(segments)-1]
	if m := prefixedName.FindStringSubmatch(last); m != nil {
		last, qualified = m[1], m[1]
		segments[len(segments)-1] = last
	}
	if strings.Contains(last, Unknown) {
		return Component{}, false
	}

	c = Component{
		Kind:      KindImage,
		Name:      CanonicalName(last),
		Qualified: qualified,
		Partial:   strings.Contains(repository, Unknown),
		Raw:       ClipReference(raw),
	}
	c.Version, c.Spec = imageVersion(tag, digest)
	if namesake, found := namesakes[lastTwo(segments)]; found {
		c.Name = namesake
	} else if m := versionedName.FindStringSubmatch(last); m != nil {
		c.Name = CanonicalName(m[1])
		if named := nameVersion(m[1], m[2]); !refines(c.Spec, named) {
			c.Version, c.Spec = named, version.ParseTag(named)
		}
	} else if m := variantName.FindStringSubmatch(last); m != nil {
		c.Name = CanonicalName(m[1])
	}
	if line := version.ParseNodeTag(tag); c.Name == "node" && !c.Spec.Known() && line.Known() {
		c.Spec = line
	}
	return c, true
}

// withoutUserInfo drops "user:password@", which stands before a "/", unlike a digest.
func withoutUserInfo(ref string) string {
	at := strings.LastIndexByte(ref[:strings.LastIndexByte(ref, '/')+1], '@')
	return ref[at+1:]
}

// cutTag splits at the first ":" after the last "/". A valid reference has one
// at most; "node:${TAG:-26}" has two, and its name is still node.
func cutTag(named string) (repository, tag string) {
	name := strings.LastIndex(named, "/") + 1
	last, tag, _ := strings.Cut(named[name:], ":")
	return named[:name] + last, tag
}

// qualify adds the registry and path Docker would use. Of a path that is not
// resolved it keeps what follows the last unknown part.
func qualify(segments []string) string {
	path := strings.Join(segments, "/")
	first := segments[0]
	switch {
	case strings.Contains(path, Unknown):
		_, known, _ := strings.Cut(path[strings.LastIndex(path, Unknown):], "/")
		return known
	case len(segments) == 1:
		return "docker.io/library/" + path
	case first != "localhost" && !strings.ContainsAny(first, ".:"):
		return "docker.io/" + path
	}
	return path
}

func lastTwo(segments []string) string {
	return strings.Join(segments[max(0, len(segments)-2):], "/")
}

func imageVersion(tag, digest string) (string, version.Spec) {
	if m := unresolvedVariant.FindStringSubmatch(tag); m != nil {
		tag = m[1]
	}
	switch {
	case strings.Contains(tag, Unknown):
		return "", version.Unknown("tag not resolved statically")
	case tag != "":
		return tag, version.ParseTag(tag)
	case digest != "":
		return "", version.Unknown("pinned by digest only")
	}
	return "", version.Unknown("no tag (defaults to latest)")
}

// nameVersion reads the number in an image name. "python312" is 3.12: as 312
// it would be clean for every rule about Python.
func nameVersion(runtime, number string) string {
	isGlued := (runtime == "python" || runtime == "php") && len(number) > 1 && !strings.Contains(number, ".")
	if isGlued {
		return number[:1] + "." + number[1:]
	}
	return number
}

// refines reports whether a tag's version lies within the version in the image
// name, prereleases included. If not, the tag counts something else, such as
// the builds of the image in ubi9/nodejs-22:1-1730.
func refines(tag version.Spec, named string) bool {
	lowest := named + strings.Repeat(".0", 2-strings.Count(named, ".")) + "-0"
	within, err := version.ParseConstraint(">=" + lowest + " <=" + named)
	return err == nil && tag.Known() && version.Match(tag, within).Outcome == version.Confirmed
}

// CanonicalName maps a package, image or tool name to the runtime it provides:
// nodejs -> node, golang -> go, python3 -> python, php-fpm -> php. Unknown
// names are returned lower-cased.
func CanonicalName(name string) string {
	lower := strings.ToLower(name)
	switch lower {
	case "nodejs", "node.js":
		return "node"
	case "golang":
		return "go"
	case "python3":
		return "python"
	case "php-fpm", "php-cli", "php-apache":
		return "php"
	}
	return lower
}

// LambdaRuntime maps an AWS Lambda runtime identifier to a runtime name and
// version: "nodejs26.x" -> ("node", "26"), "python3.12" -> ("python", "3.12").
func LambdaRuntime(id string) (name, ver string, ok bool) {
	m := lambdaPattern.FindStringSubmatch(id)
	if m == nil {
		return "", "", false
	}
	if m[1] == "dotnetcore" {
		return "dotnet", m[2], true
	}
	return CanonicalName(m[1]), m[2], true
}
