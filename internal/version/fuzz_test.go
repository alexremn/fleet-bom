// SPDX-License-Identifier: Apache-2.0

package version_test

import (
	"cmp"
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/version"
)

var fuzzSeeds = []string{
	"", "26", "26.1.0", "v4", ">=26.0.0 <26.15.1", "^8.1 || ^8.2", "^7.4|^8", "~> 5.80", "!=3.9.*", "lts/*", "1.2 - 1.4",
	"26.0.0-rc.2-alpine", "8.0.mysql_aurora.3.05.2", "18446744073709551615", "9223372036854775807.9223372036854775807.9223372036854775807",
	"<=9223372036854775807", "1.2.3-0.00.a+b", "\xff\xfe", "26-\uFFFD", "26.1.0-rc...", ">=1,,<2", "*.*.*", "x",
}

var everything = mustConstraint("*")

func mustConstraint(raw string) version.Constraint {
	c, err := version.ParseConstraint(raw)
	if err != nil {
		panic(err)
	}
	return c
}

// checkSpec holds for every Spec, whatever the input was.
func checkSpec(t *testing.T, s version.Spec) {
	t.Helper()
	if s.Known() == (s.Reason() != "") {
		t.Fatalf("known=%v with reason %q", s.Known(), s.Reason())
	}
	if s.Exact() && !s.Known() {
		t.Fatal("an unknown spec cannot be exact")
	}
	if strings.Contains(s.Reason(), "\uFFFD") {
		t.Fatalf("the placeholder leaks into %q", s.Reason())
	}
	want := version.Possible
	if s.Known() {
		want = version.Confirmed
	}
	if got := version.Match(s, everything).Outcome; got != want {
		t.Fatalf("against *: %s, want %s", got, want)
	}
	node := mustConstraint(nodeRange)
	if got := version.Match(s, node).Outcome; s.Exact() && got == version.Possible {
		t.Fatal("an exact version is never only possible")
	}
}

func FuzzParseSpec(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		checkSpec(t, version.ParseSpec(raw, version.Semver))
		checkSpec(t, version.ParseSpec(raw, version.Composer))
	})
}

func FuzzParseTag(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) { checkSpec(t, version.ParseTag(raw)) })
}

func FuzzParseConstraint(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		c, err := version.ParseConstraint(raw)
		if err != nil {
			return
		}
		if c.String() != raw || c.IsZero() {
			t.Fatalf("text not kept: %q", c.String())
		}
		// What the rule side accepts, the declared side accepts too and overlaps,
		// unless it selects prereleases only and names none (">1.2.3 <1.2.4").
		if !strings.Contains(raw, "-") {
			return
		}
		s := version.ParseSpec(raw, version.Semver)
		if !s.Known() {
			t.Fatalf("accepted as a constraint, unknown as a spec: %s", s.Reason())
		}
		if version.Match(s, c).Outcome == version.NoMatch {
			t.Fatal("a declaration does not overlap its own constraint")
		}
	})
}

// The oracle below is a second, deliberately naive implementation of the
// tables of section 2.1: a predicate on one version instead of interval sets.

type oracleVersion struct {
	n   [3]int
	pre int // index into prereleases
}

// prereleases in ascending order; the last one, "", is the release.
var prereleases = []string{"0", "0.0", "1", "alpha", "alpha.0.3.0", "alpha.0.4.0", "rc.1", ""}

func (v oracleVersion) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.n[0], v.n[1], v.n[2])
	if p := prereleases[v.pre]; p != "" {
		s += "-" + p
	}
	return s
}

func (v oracleVersion) compare(w oracleVersion) int {
	return cmp.Or(cmp.Compare(v.n[0], w.n[0]), cmp.Compare(v.n[1], w.n[1]), cmp.Compare(v.n[2], w.n[2]), cmp.Compare(v.pre, w.pre))
}

type comparator struct {
	op    string
	v     oracleVersion
	given int
}

var oracleOps = []string{"", "=", "==", "!=", ">", ">=", "<", "<=", "~", "^", "~>", "~="}

func (c comparator) String() string {
	if c.given == 3 {
		return c.op + c.v.String()
	}
	parts := make([]string, c.given)
	for i := range parts {
		parts[i] = fmt.Sprint(c.v.n[i])
	}
	return c.op + strings.Join(parts, ".")
}

// prefix compares only the first n parts.
func prefix(v, w oracleVersion, n int) int {
	for i := range n {
		if d := cmp.Compare(v.n[i], w.n[i]); d != 0 {
			return d
		}
	}
	return 0
}

func (c comparator) selects(v oracleVersion) bool {
	base := c.v // padded with zeros when partial
	equal := v.compare(base) >= 0 && prefix(v, base, c.given) == 0
	if c.given == 3 {
		equal = v == base
	}
	within := func(parts int) bool { return v.compare(base) >= 0 && prefix(v, base, parts) == 0 }
	switch c.op {
	case "!=":
		return !equal
	case ">":
		if c.given == 3 {
			return v.compare(base) > 0
		}
		next := oracleVersion{pre: len(prereleases) - 1}
		copy(next.n[:c.given], base.n[:c.given])
		next.n[c.given-1]++
		return v.compare(next) >= 0
	case ">=":
		return v.compare(base) >= 0
	case "<":
		if c.given == 3 {
			return v.compare(base) < 0
		}
		return prefix(v, base, c.given) < 0
	case "<=":
		if c.given == 3 {
			return v.compare(base) <= 0
		}
		return prefix(v, base, c.given) <= 0
	case "~":
		return within(min(c.given, 2))
	case "^":
		fixed := 1
		for fixed < c.given && base.n[fixed-1] == 0 {
			fixed++
		}
		return within(fixed)
	case "~>", "~=":
		return within(max(1, c.given-1))
	default:
		return equal
	}
}

// reader turns fuzz bytes into small numbers; an exhausted reader gives zeros.
type reader struct{ data []byte }

func (r *reader) below(n int) int {
	if len(r.data) == 0 {
		return 0
	}
	b := r.data[0]
	r.data = r.data[1:]
	return int(b) % n
}

func (r *reader) version() oracleVersion {
	return oracleVersion{n: [3]int{r.below(4), r.below(4), r.below(4)}, pre: r.below(len(prereleases))}
}

func (r *reader) expression() (text string, groups [][]comparator) {
	alternatives := make([]string, 0, 3)
	for range 1 + r.below(3) {
		var group []comparator
		var words []string
		for range 1 + r.below(3) {
			c := comparator{op: oracleOps[r.below(len(oracleOps))], given: 1 + r.below(3), v: r.version()}
			if c.given < 3 {
				c.v.pre = len(prereleases) - 1
				for i := c.given; i < 3; i++ {
					c.v.n[i] = 0
				}
			}
			group = append(group, c)
			words = append(words, c.String())
		}
		groups = append(groups, group)
		alternatives = append(alternatives, strings.Join(words, " "))
	}
	return strings.Join(alternatives, " || "), groups
}

func selectedBy(groups [][]comparator, v oracleVersion) (some, every bool) {
	every = true
	for _, group := range groups {
		all := true
		for _, c := range group {
			all = all && c.selects(v)
		}
		some = some || all
		every = every && all
	}
	return some, every
}

func checkShared(t *testing.T, declared version.Spec, c version.Constraint, v oracleVersion, selected bool) {
	t.Helper()
	holds := version.Match(declared, mustConstraint(v.String())).Outcome != version.NoMatch
	if holds && selected && version.Match(declared, c).Outcome == version.NoMatch {
		t.Fatalf("a declaration is clean against %q, but both hold %s", c, v)
	}
}

// FuzzMatchAgreesWithPointMembership: an exact version is Confirmed exactly
// when it lies in the constraint, and never Possible; and what Match says about
// a floating declaration agrees with every version it can resolve to.
func FuzzMatchAgreesWithPointMembership(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24})
	f.Add([]byte{0, 1, 5, 2, 1, 0, 0, 7, 6, 2, 1, 3, 1, 7, 2, 1, 3, 0, 6, 1, 1, 1, 1, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		r := &reader{data}
		point := r.version()
		partial := 1 + r.below(2)
		text, groups := r.expression()

		some, every := selectedBy(groups, point)
		c, err := version.ParseConstraint(text)
		if err != nil {
			if !strings.Contains(err.Error(), "selects no version") || every {
				t.Fatalf("%q: %v", text, err)
			}
			return
		}

		want := version.NoMatch
		if some {
			want = version.Confirmed
		}
		if got := version.Match(version.ParseSpec(point.String(), version.Semver), c).Outcome; got != want {
			t.Fatalf("%s against %q: got %s, want %s", point, text, got, want)
		}

		// A declared range and a rule that share a version are never clean.
		declaredText, _ := r.expression()
		declared := version.ParseSpec(declaredText, version.Semver)
		checkShared(t, declared, c, point, some)

		point.pre = len(prereleases) - 1
		some, _ = selectedBy(groups, point)
		checkShared(t, declared, c, point, some)
		floating := strings.Join(strings.Split(point.String(), ".")[:partial], ".")
		for _, tag := range []string{floating, point.String() + "-dev"} {
			switch got := version.Match(version.ParseTag(tag), c).Outcome; {
			case got == version.Confirmed && !some:
				t.Fatalf("%s confirmed against %q, but %s is outside", tag, text, point)
			case got == version.NoMatch && some:
				t.Fatalf("%s clean against %q, but %s is inside", tag, text, point)
			}
		}
	})
}
