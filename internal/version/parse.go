// SPDX-License-Identifier: Apache-2.0

package version

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alexremn/fleet-bom/internal/redact"
)

const (
	// maxExpression bounds a range expression. Real ones have a few dozen bytes.
	maxExpression = 1024
	// maxQuoted bounds how much of an input a message repeats.
	maxQuoted = 200

	blanks    = " \t\r\n"
	operators = "=!<>~^"
)

var errEmpty = errors.New("empty version constraint")

// grammar holds what differs between the users of the range syntax.
type grammar struct {
	composer bool // "~1.2" may grow in the minor, "|" is OR
	declared bool // a manifest, not a rule: see operand.excluded
}

// parseGroups returns the set of every alternative of a range expression.
func (g grammar) parseGroups(raw string) ([][]interval, error) {
	if len(raw) > maxExpression {
		return nil, fmt.Errorf("version constraint is longer than %d bytes", maxExpression)
	}
	separator := "||"
	if g.composer {
		raw = strings.ReplaceAll(raw, "||", "|")
		separator = "|"
	}
	var groups [][]interval
	for _, text := range strings.Split(raw, separator) {
		set, err := g.parseGroup(text)
		if err != nil {
			return nil, err
		}
		groups = append(groups, set)
	}
	return groups, nil
}

// parseGroup reads comparators joined by spaces or commas (AND).
func (g grammar) parseGroup(text string) ([]interval, error) {
	rest := strings.Trim(text, blanks)
	if rest == "" {
		return nil, errEmpty
	}
	set := all()
	for {
		version := strings.TrimLeft(rest, operators)
		op := rest[:len(rest)-len(version)]
		version = strings.TrimLeft(version, blanks)
		if !isOperator(op) {
			return nil, fmt.Errorf("unexpected %s", quote(op))
		}
		end := strings.IndexAny(version, blanks+",")
		if end < 0 {
			end = len(version)
		}
		version, rest = version[:end], version[end:]
		if version == "" {
			if op == "" {
				return nil, errors.New(`unexpected ","`)
			}
			return nil, fmt.Errorf("no version after %s", quote(op))
		}
		operand, err := parseOperand(version)
		if err != nil {
			return nil, err
		}
		set = intersect(set, g.selects(op, operand))

		rest = strings.TrimLeft(rest, blanks)
		if rest == "" {
			return set, nil
		}
		if after, isComma := strings.CutPrefix(rest, ","); isComma {
			if rest = strings.TrimLeft(after, blanks); rest == "" {
				return nil, errors.New(`unexpected ","`)
			}
		}
	}
}

func isOperator(op string) bool {
	switch op {
	case "", "=", "==", "!=", ">", ">=", "<", "<=", "~", "^", "~>", "~=":
		return true
	}
	return false
}

// operand is the version of one comparator. Parts that are not given are zero.
type operand struct {
	point
	given    int  // how many numbers were given, 0 to 3
	wildcard bool // "26.x", as opposed to "26"
}

// set returns the versions the operand stands for without an operator.
func (o operand) set() []interval {
	switch o.given {
	case 0:
		return all()
	case 3:
		return between(o.point, o.next())
	}
	return between(o.point, o.bump(o.given))
}

// excluded returns what ">" and "!=" leave out. npm reads ">3.11" as ">3.11.x",
// and so do rules. PEP 440, Terraform and Composer read a declared ">3.11" as
// ">3.11.0"; since the manifests share one dialect, a declaration gets the
// reading that can resolve to more versions.
func (g grammar) excluded(o operand) []interval {
	if g.declared && !o.wildcard && o.given < 3 {
		return between(o.point, o.next())
	}
	return o.set()
}

// selects returns the versions one comparator allows.
func (g grammar) selects(op string, o operand) []interval {
	if o.given == 0 {
		if op == ">" || op == "<" || op == "!=" {
			return nil
		}
		return all()
	}
	switch op {
	case "!=":
		return complement(g.excluded(o))
	case ">":
		above := *g.excluded(o)[0].hi
		if o.given < 3 && above.patch == 0 {
			above.pre = "" // ">20" starts at 21.0.0, not at its prereleases
		}
		return from(above)
	case ">=":
		return from(o.point)
	case "<":
		if o.given < 3 {
			o.pre = "0" // "<27" excludes the prereleases of 27.0.0
		}
		return between(lowest, o.point)
	case "<=":
		return between(lowest, *o.set()[0].hi)
	case "^":
		return between(o.point, o.bump(o.firstNonZero()))
	case "~":
		if g.composer {
			return between(o.point, o.bump(max(1, o.given-1)))
		}
		return between(o.point, o.bump(min(2, o.given)))
	case "~>", "~=":
		return between(o.point, o.bump(max(1, o.given-1)))
	}
	return o.set()
}

// firstNonZero returns the part "^" keeps fixed: the first one that is not
// zero, or the last one given.
func (o operand) firstNonZero() int {
	switch {
	case o.major > 0 || o.given == 1:
		return 1
	case o.minor > 0 || o.given == 2:
		return 2
	}
	return 3
}

// parseOperand reads [v]part[.part[.part]][-prerelease][+build].
func parseOperand(text string) (operand, error) {
	invalid := fmt.Errorf("invalid version %s", quote(text))
	core, build, hasBuild := strings.Cut(strings.TrimPrefix(text, "v"), "+")
	core, pre, hasPre := strings.Cut(core, "-")
	if (hasBuild && !validIdentifiers(build)) || (hasPre && !validIdentifiers(pre)) {
		return operand{}, invalid
	}
	parts := strings.Split(core, ".")
	if len(parts) > 3 {
		return operand{}, invalid
	}
	o := operand{}
	numbers := []*uint64{&o.major, &o.minor, &o.patch}
	for i, part := range parts {
		if part == "x" || part == "X" || part == "*" {
			o.wildcard = true
			continue
		}
		n, ok := parseNumber(part)
		if !ok {
			return operand{}, invalid
		}
		if !o.wildcard { // "1.x.3" means "1.x"
			*numbers[i] = n
			o.given++
		}
	}
	if hasPre && o.given != 3 {
		return operand{}, fmt.Errorf("a prerelease needs a three-part version: %s", quote(text))
	}
	o.pre = pre
	return o, nil
}

// parseNumber accepts digits below 1<<63, which leaves room for bump.
func parseNumber(s string) (uint64, bool) {
	if !isDigits(s) {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 63)
	return n, err == nil
}

// validIdentifiers checks the dot-separated identifiers of semver.org.
func validIdentifiers(s string) bool {
	for id := range strings.SplitSeq(s, ".") {
		if id == "" {
			return false
		}
		for _, r := range id {
			if r != '-' && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
				return false
			}
		}
	}
	return true
}

// quote is %q for messages, with a bound on the length.
func quote(s string) string {
	s = redact.URLs(s) // before the cut, which could leave half of a password
	if len(s) <= maxQuoted {
		return strconv.Quote(s)
	}
	cut := maxQuoted
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strconv.Quote(s[:cut] + "...")
}
