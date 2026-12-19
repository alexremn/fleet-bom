// SPDX-License-Identifier: Apache-2.0

package pathmatch

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// compileGlob turns a glob without its leading and trailing slash into a
// matcher of whole paths. The regular expressions are RE2: linear time,
// whatever the scanned repository puts in its ignore files.
func compileGlob(glob string, d Dialect) (func(string) bool, error) {
	if !strings.ContainsAny(glob, `*?[\`) {
		return func(path string) bool { return path == glob }, nil
	}
	var expr strings.Builder
	expr.WriteString(`(?s)\A`)
	for i := 0; i < len(glob); {
		part, n, err := next(glob, i, d)
		if err != nil {
			return nil, err
		}
		expr.WriteString(part)
		i += n
	}
	expr.WriteString(`\z`)
	re, err := regexp.Compile(expr.String())
	if err != nil {
		return nil, fmt.Errorf("pattern %q: %w", glob, err)
	}
	return func(path string) bool { return re.MatchString(bytesAsRunes(path)) }, nil
}

// next translates the element of glob at i and returns its length.
func next(glob string, i int, d Dialect) (expr string, n int, err error) {
	switch c := glob[i]; {
	case c == '*':
		expr, n = asterisks(glob, i, d)
		return expr, n, nil
	case c == '?':
		return `[^/]`, 1, nil
	case c == '[' && d == Gitignore:
		return class(glob[i:])
	case c == '\\':
		if i+1 == len(glob) {
			return "", 0, errors.New("pattern ends with a backslash")
		}
		return literal(glob[i+1]), 2, nil
	default:
		return literal(c), 1, nil
	}
}

// asterisks translates a run of "*". Two or more cross directories when they
// fill a whole path segment.
func asterisks(glob string, i int, d Dialect) (expr string, n int) {
	before, rest := glob[:i], strings.TrimLeft(glob[i:], "*")
	n = len(glob) - i - len(rest)
	opens := before == "" || strings.HasSuffix(before, "/") ||
		// git compares a literal prefix first and then starts afresh: "a/b**" is "a/b" and anything.
		d == Gitignore && !strings.ContainsAny(before, `*?[\`)
	switch {
	case n == 1 || !opens:
		return `[^/]*`, n
	case rest == "" || strings.HasPrefix(rest, `\/`):
		return `.*`, n
	case rest[0] == '/':
		return `(?:.*/)?`, n + 1
	default:
		return `[^/]*`, n
	}
}

var errUnterminated = errors.New("unterminated character class")

// class translates a bracket expression, with git's rules: a first "]" is a
// member, "\" escapes, and "/" never matches.
func class(glob string) (expr string, n int, err error) {
	i := 1
	negated := strings.HasPrefix(glob[i:], "!") || strings.HasPrefix(glob[i:], "^")
	if negated {
		i++
	}
	var members [256]bool
	low := -1
	for first := true; i < len(glob) && (first || glob[i] != ']'); first = false {
		if n, low, err = addMember(&members, glob[i:], low); err != nil {
			return "", 0, err
		}
		i += n
	}
	if i >= len(glob) {
		return "", 0, errUnterminated
	}
	return bracket(members, negated), i + 1, nil
}

// addMember adds the element at the start of s: "a", "-z", "\]" or "[:alpha:]".
// low is the previous element when it can start a range, else -1; the new low
// is returned with the length of the element.
func addMember(members *[256]bool, s string, low int) (n, newLow int, err error) {
	if name, ok := className(s); ok {
		re, err := regexp.Compile(`[[:` + name + `:]]`)
		if err != nil {
			return 0, 0, fmt.Errorf("unknown character class %q", name)
		}
		for b := range utf8.RuneSelf {
			members[b] = members[b] || re.MatchString(string(rune(b)))
		}
		return len(name) + len("[::]"), -1, nil
	}
	isRange := s[0] == '-' && low >= 0 && len(s) > 1 && s[1] != ']'
	if isRange {
		n++
	}
	if s[n] == '\\' {
		if n++; n == len(s) {
			return 0, 0, errUnterminated
		}
	}
	high := int(s[n])
	if !isRange {
		members[high] = true
		return n + 1, high, nil
	}
	for b := low; b <= high; b++ {
		members[b] = true
	}
	return n + 1, -1, nil
}

// className reads "[:alpha:]" at the start of s.
func className(s string) (string, bool) {
	rest, ok := strings.CutPrefix(s, "[:")
	if !ok {
		return "", false
	}
	end := strings.IndexByte(rest, ']')
	if end < 1 {
		return "", false
	}
	return strings.CutSuffix(rest[:end], ":")
}

func bracket(members [256]bool, negated bool) string {
	var expr strings.Builder
	expr.WriteByte('[')
	for b, member := range members {
		if member != negated && b != '/' {
			fmt.Fprintf(&expr, `\x{%x}`, b)
		}
	}
	if expr.Len() == 1 {
		return `[^\x00-\x{10FFFF}]` // nothing
	}
	expr.WriteByte(']')
	return expr.String()
}

func literal(b byte) string { return regexp.QuoteMeta(string(rune(b))) }

// bytesAsRunes maps every byte to one rune, because git's wildcards work on
// bytes and a path need not be valid UTF-8.
func bytesAsRunes(s string) string {
	var out strings.Builder
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			out.Grow(2 * len(s))
			for _, b := range []byte(s) {
				out.WriteRune(rune(b))
			}
			return out.String()
		}
	}
	return s
}
