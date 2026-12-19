// SPDX-License-Identifier: Apache-2.0

// Package pathmatch implements the one glob dialect shared by .gitignore,
// .fleet-bom-ignore and CODEOWNERS.
package pathmatch

import (
	"errors"
	pathpkg "path"
	"strings"
)

// Dialect selects the differences between the two documented formats.
type Dialect int

const (
	Gitignore  Dialect = iota // "!" negation and [a-z] classes
	Codeowners                // no negation, no classes, "dir/*" does not descend
)

// Pattern is one compiled line.
type Pattern struct {
	Negated  bool // Gitignore only
	dirOnly  bool // a trailing slash: directories only
	anyDepth bool // no other slash: compared with the last path segment
	direct   bool // Codeowners "dir/*": the files of a directory, not its sub-directories
	match    func(string) bool
}

// Compile compiles one pattern (no owners, no comment). It fails for a
// pattern that can never match.
func Compile(pattern string, d Dialect) (*Pattern, error) {
	p := &Pattern{}
	glob := trimTrailingSpaces(pattern)
	if d == Gitignore {
		glob, p.Negated = strings.CutPrefix(glob, "!")
	}
	glob, p.dirOnly = strings.CutSuffix(glob, "/")
	p.anyDepth = !strings.Contains(glob, "/")
	glob = strings.TrimPrefix(glob, "/")
	if glob == "" {
		return nil, errors.New("empty pattern")
	}
	// "dir/*/" names directories, so it owns what is below them.
	p.direct = d == Codeowners && !p.dirOnly && pathpkg.Base(glob) == "*"

	var err error
	p.match, err = compileGlob(glob, d)
	return p, err
}

// Match reports whether the pattern selects path, a slash-separated path
// relative to the directory the pattern file lives in, itself or through one
// of its parent directories. isDir says whether path itself is a directory.
func (p *Pattern) Match(path string, isDir bool) bool {
	if p.matchSelf(path, isDir) {
		return true
	}
	if p.direct {
		return false
	}
	for i := range len(path) {
		if path[i] == '/' && p.matchSelf(path[:i], true) {
			return true
		}
	}
	return false
}

// matchSelf does not look at the parent directories.
func (p *Pattern) matchSelf(path string, isDir bool) bool {
	if p.dirOnly && !isDir {
		return false
	}
	if p.anyDepth {
		path = pathpkg.Base(path)
	}
	return p.match(path)
}

// trimTrailingSpaces keeps a space that a backslash escapes.
func trimTrailingSpaces(s string) string {
	end := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		} else if s[i] == ' ' {
			continue
		}
		end = i + 1
	}
	return s[:end]
}
