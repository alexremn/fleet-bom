// SPDX-License-Identifier: Apache-2.0

package version

import (
	"regexp"
	"strings"
)

// firstDateTag is the first number that is read as a date or a build number
// ("20241130", "2024.11.30") and not as a major version.
const firstDateTag = 1000

// prereleaseWord matches a tag segment that makes the version a prerelease;
// every other segment names a variant of the image.
var prereleaseWord = regexp.MustCompile(`^(?i:alpha|beta|rc|pre|preview|dev|nightly|canary|next|snapshot)(?:[0-9.]|$)`)

// devWord is the one prerelease word that also names a variant: hardened images
// publish "26.1.0-dev" as 26.1.0 with a shell and a package manager.
var devWord = regexp.MustCompile(`^(?i:dev)(?:[0-9.]|$)`)

// ParseTag parses one tag-like token: an image tag, a git ref or a package
// version ("26.1.0-alpine3.20", "26-slim", "v4", "8.2-fpm", "20.11.1-r0").
// Variant suffixes are ignored; "latest", "alpine", a branch name or a commit
// SHA give an unknown Spec.
func ParseTag(raw string) Spec {
	text := strings.TrimSpace(raw)
	if text == "" {
		return Unknown(reasonNone)
	}
	if isTemplated(text) {
		return Unknown(reasonUnresolved)
	}
	notVersion := Unknown(quote(text) + " is not a version")

	digits := text
	if text[0] == 'v' || text[0] == 'V' {
		digits = text[1:]
	}
	numbers, suffix := cutNumbers(digits)
	if len(numbers) == 0 {
		return notVersion
	}
	variant := ""
	if suffix != "" {
		if len(suffix) == 1 || !strings.Contains("-_+.", suffix[:1]) {
			return notVersion
		}
		variant = suffix[1:]
	}
	if major, ok := parseNumber(numbers[0]); !ok || major >= firstDateTag {
		return Unknown(quote(text) + " looks like a date or build number")
	}
	o, err := parseOperand(strings.Join(numbers[:min(3, len(numbers))], "."))
	if err != nil {
		return notVersion
	}
	if suffix != "" && suffix[0] != '+' && prereleaseWord.MatchString(firstSegment(variant)) {
		if suffix[0] != '-' || len(numbers) != 3 {
			return notVersion
		}
		release := o.point
		o.pre = cleanPrerelease(firstSegment(variant))
		if devWord.MatchString(firstSegment(variant)) {
			return Spec{raw: text, known: true, set: between(o.point, release.next())}
		}
	}
	return Spec{raw: text, known: true, set: o.set()}
}

// cutNumbers splits "1.2.3-x" into its leading numbers and the rest.
func cutNumbers(s string) (numbers []string, rest string) {
	for {
		rest = strings.TrimLeft(s, "0123456789")
		if rest == s {
			return numbers, rest
		}
		numbers = append(numbers, s[:len(s)-len(rest)])
		after, hasDot := strings.CutPrefix(rest, ".")
		if !hasDot || after == "" || after[0] < '0' || after[0] > '9' {
			return numbers, rest
		}
		s = after
	}
}

func firstSegment(s string) string {
	if i := strings.IndexAny(s, "-_+"); i >= 0 {
		return s[:i]
	}
	return s
}

// cleanPrerelease drops empty identifiers ("rc." is "rc").
func cleanPrerelease(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '.' }), ".")
}
