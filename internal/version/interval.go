// SPDX-License-Identifier: Apache-2.0

package version

import (
	"cmp"
	"slices"
	"strings"
)

// point is a position on the semver order; pre is "" for a release.
type point struct {
	major, minor, patch uint64
	pre                 string
}

// lowest is the first point of the order: nothing precedes 0.0.0-0.
var lowest = point{pre: "0"}

// next returns the point directly above p. Every point has one (1.2.3 is
// followed by 1.2.4-0, 1.2.3-rc by 1.2.3-rc.0), so half-open intervals can
// express every set without rounding.
func (p point) next() point {
	if p.pre != "" {
		p.pre += ".0"
		return p
	}
	return p.bump(3)
}

// bump raises the part-th number (1 is major), clears what follows and returns
// the lowest point of that version: bump(2) of 1.2.3 is 1.3.0-0. The parser
// keeps numbers below 1<<63, so it cannot overflow.
func (p point) bump(part int) point {
	switch part {
	case 1:
		return point{major: p.major + 1, pre: "0"}
	case 2:
		return point{major: p.major, minor: p.minor + 1, pre: "0"}
	default:
		return point{major: p.major, minor: p.minor, patch: p.patch + 1, pre: "0"}
	}
}

// compare orders points by semver precedence (semver.org, section 11).
func compare(a, b point) int {
	return cmp.Or(
		cmp.Compare(a.major, b.major),
		cmp.Compare(a.minor, b.minor),
		cmp.Compare(a.patch, b.patch),
		comparePrerelease(a.pre, b.pre),
	)
}

func comparePrerelease(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	for {
		idA, restA, moreA := strings.Cut(a, ".")
		idB, restB, moreB := strings.Cut(b, ".")
		if c := compareIdentifier(idA, idB); c != 0 {
			return c
		}
		if !moreA || !moreB {
			return cmp.Compare(btoi(moreA), btoi(moreB))
		}
		a, b = restA, restB
	}
}

func compareIdentifier(a, b string) int {
	numA, numB := isDigits(a), isDigits(b)
	switch {
	case numA && numB:
		a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	case numA:
		return -1
	case numB:
		return 1
	}
	return cmp.Compare(a, b)
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// interval is the range [lo, hi); a nil hi is unbounded.
type interval struct {
	lo point
	hi *point
}

// A set is a sorted list of disjoint, non-adjacent, non-empty intervals.

func between(lo, hi point) []interval { return normalize([]interval{{lo, &hi}}) }

func from(lo point) []interval { return []interval{{lo: lo}} }

func all() []interval { return from(lowest) }

// endsBefore reports whether the interval ends at or before p.
func (i interval) endsBefore(p point) bool { return i.hi != nil && compare(*i.hi, p) <= 0 }

// lowerEnd returns the smaller of two upper bounds.
func lowerEnd(a, b *point) *point {
	if a == nil || (b != nil && compare(*b, *a) < 0) {
		return b
	}
	return a
}

// normalize drops empty intervals, sorts the rest and merges what touches.
func normalize(in []interval) []interval {
	in = slices.DeleteFunc(in, func(i interval) bool { return i.endsBefore(i.lo) })
	slices.SortFunc(in, func(a, b interval) int { return compare(a.lo, b.lo) })
	var out []interval
	for _, next := range in {
		if len(out) == 0 {
			out = append(out, next)
			continue
		}
		last := &out[len(out)-1]
		switch {
		case last.hi != nil && compare(*last.hi, next.lo) < 0:
			out = append(out, next)
		case last.hi != nil && (next.hi == nil || compare(*next.hi, *last.hi) > 0):
			last.hi = next.hi
		}
	}
	return out
}

func intersect(a, b []interval) []interval {
	var out []interval
	for _, x := range a {
		for _, y := range b {
			lo := x.lo
			if compare(y.lo, lo) > 0 {
				lo = y.lo
			}
			out = append(out, interval{lo, lowerEnd(x.hi, y.hi)})
		}
	}
	return normalize(out)
}

func complement(set []interval) []interval {
	var out []interval
	start := &point{pre: lowest.pre}
	for _, i := range set {
		lo := i.lo
		out = append(out, interval{*start, &lo})
		if start = i.hi; start == nil {
			return normalize(out)
		}
	}
	return normalize(append(out, interval{lo: *start}))
}

// hasRelease reports whether the set holds a version without a prerelease.
func hasRelease(set []interval) bool {
	return slices.ContainsFunc(set, func(i interval) bool {
		first := i.lo // the first release at or above lo
		first.pre = ""
		return !i.endsBefore(first)
	})
}

func isSubset(a, b []interval) bool { return len(intersect(a, complement(b))) == 0 }
