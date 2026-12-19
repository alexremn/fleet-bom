// SPDX-License-Identifier: Apache-2.0

package scan

import (
	"slices"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/pathmatch"
)

// Filter applies to a flat path list what Discover applies while walking,
// except .gitignore: skipped directories, Classify and the given ignore files
// (gitignore syntax, later files and later lines win). No ignore file removes
// CODEOWNERS or .fleet-bom-ignore itself. The result is sorted.
func Filter(paths []string, ignoreFiles ...[]byte) []string {
	var own ignoreList
	for _, content := range ignoreFiles {
		own = append(own, pathmatch.ParseIgnore(content))
	}
	var kept []string
	for _, path := range paths {
		if model.SkippedDir(path) {
			continue
		}
		switch model.Classify(path) {
		case model.FileNone:
		case model.FileMeta:
			kept = append(kept, path)
		default:
			if !own.ignoresBelow(path) {
				kept = append(kept, path)
			}
		}
	}
	slices.Sort(kept)
	return kept
}

// ignoreList holds the ignore files of one directory; later ones win.
type ignoreList []*pathmatch.Ignore

func (l ignoreList) decide(path string, isDir bool) (ignored, matched bool) {
	for _, ignore := range slices.Backward(l) {
		if ignored, matched = ignore.Decide(path, isDir); matched {
			return ignored, true
		}
	}
	return false, false
}

// ignoresBelow decides about a file from the top directory down: nothing below
// an ignored directory comes back.
func (l ignoreList) ignoresBelow(path string) bool {
	for i := range len(path) {
		if path[i] != '/' {
			continue
		}
		if ignored, _ := l.decide(path[:i], true); ignored {
			return true
		}
	}
	ignored, _ := l.decide(path, false)
	return ignored
}

// gitignore is the .gitignore file of dir ("" or with a trailing slash).
type gitignore struct {
	dir    string
	ignore *pathmatch.Ignore
}

// gitignores holds the files that apply to a directory, the root's first; the
// deepest one wins.
type gitignores []gitignore

func (g gitignores) ignores(path string, isDir bool) bool {
	for _, file := range slices.Backward(g) {
		if ignored, matched := file.ignore.Decide(path[len(file.dir):], isDir); matched {
			return ignored
		}
	}
	return false
}
