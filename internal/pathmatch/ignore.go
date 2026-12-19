// SPDX-License-Identifier: Apache-2.0

package pathmatch

import (
	"slices"
	"strings"
)

// Ignore is the content of one ignore file.
type Ignore struct{ patterns []*Pattern }

// ParseIgnore reads gitignore syntax; a line that does not compile is skipped.
func ParseIgnore(content []byte) *Ignore {
	ig := &Ignore{}
	text := strings.TrimPrefix(string(content), "\ufeff")
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.HasPrefix(line, "#") {
			continue
		}
		if p, err := Compile(line, Gitignore); err == nil {
			ig.patterns = append(ig.patterns, p)
		}
	}
	return ig
}

// Decide returns the verdict of the last pattern that matches path itself, and
// whether any pattern matched. As in git, the parent directories are a separate
// question: a caller asks about each of them first, from the top down, and
// nothing below an ignored directory can be brought back.
func (ig *Ignore) Decide(path string, isDir bool) (ignored, matched bool) {
	for _, p := range slices.Backward(ig.patterns) {
		if p.matchSelf(path, isDir) {
			return !p.Negated, true
		}
	}
	return false, false
}
