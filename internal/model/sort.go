// SPDX-License-Identifier: Apache-2.0

package model

import (
	"cmp"
	"slices"
	"strings"
)

// SortComponents orders by Repo, File, Line, Kind, Name, Version, Raw and
// removes exact duplicates of that key. Components that differ in Hidden only
// are not duplicates; they keep their order, which would tell about the names.
func SortComponents(cs []Component) []Component {
	cs = slices.Clone(cs)
	slices.SortStableFunc(cs, func(a, b Component) int {
		// Of two duplicates the first one stays: the one that is not a guess.
		return cmp.Or(compareComponents(a, b), strings.Compare(a.Assumed, b.Assumed))
	})
	return dropDuplicates(cs, compareComponents, func(c Component) string { return c.Hidden })
}

// dropDuplicates keeps the first of the elements that are equal in compare and
// in their hidden name. The slice is sorted by compare.
func dropDuplicates[T any](sorted []T, compare func(a, b T) int, hidden func(T) string) []T {
	var last T
	var seen map[string]bool // the hidden names among the elements equal to last
	return slices.DeleteFunc(sorted, func(v T) bool {
		if seen == nil || compare(last, v) != 0 {
			last, seen = v, map[string]bool{}
		}
		name := hidden(v)
		isDuplicate := seen[name]
		seen[name] = true
		return isDuplicate
	})
}

// compareComponents ends with Qualified: one expression can name the same image
// in two registries, and these are not duplicates.
func compareComponents(a, b Component) int {
	return cmp.Or(
		strings.Compare(a.Repo, b.Repo),
		strings.Compare(a.File, b.File),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Kind, b.Kind),
		strings.Compare(a.Name, b.Name),
		strings.Compare(a.Version, b.Version),
		strings.Compare(a.Raw, b.Raw),
		strings.Compare(a.Qualified, b.Qualified),
	)
}

// SortWarnings orders by Repo, File, Line, Code, Message and removes duplicates.
func SortWarnings(ws []Warning) []Warning {
	ws = slices.Clone(ws)
	slices.SortFunc(ws, func(a, b Warning) int {
		return cmp.Or(
			strings.Compare(a.Repo, b.Repo),
			strings.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			strings.Compare(a.Code, b.Code),
			strings.Compare(a.Message, b.Message),
		)
	})
	return slices.Compact(ws)
}

// SortFindings orders by severity (critical first), rule ID, then the
// component key of SortComponents, and removes duplicates.
func SortFindings(fs []Finding) []Finding {
	fs = slices.Clone(fs)
	slices.SortStableFunc(fs, compareFindings)
	return dropDuplicates(fs, compareFindings, func(f Finding) string { return f.Component.Hidden })
}

func compareFindings(a, b Finding) int {
	return cmp.Or(
		cmp.Compare(b.Severity.Rank(), a.Severity.Rank()),
		strings.Compare(a.Rule.ID, b.Rule.ID),
		compareComponents(a.Component, b.Component),
	)
}
