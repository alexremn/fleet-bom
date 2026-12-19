// SPDX-License-Identifier: Apache-2.0

package scan

import (
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/pathmatch"
)

// IgnoreFile is read at the root of every repository, local or remote.
const IgnoreFile = ".fleet-bom-ignore"

// walker collects the repositories of one Discover call.
type walker struct {
	extra    *pathmatch.Ignore
	arg      string // the argument being walked, as given
	repos    []*model.Repo
	places   map[*model.Repo]place
	warnings []model.Warning
}

// place says where a repository is.
type place struct {
	root  string // absolute
	shown string // through the argument that led to it, for messages
}

// tree is the repository being walked.
type tree struct {
	repo   *model.Repo
	root   string                       // absolute
	prefix string                       // its slash path below the argument; "" for the argument itself
	own    ignoreList                   // .fleet-bom-ignore, then --ignore-file
	git    map[string]*pathmatch.Ignore // the .gitignore files by directory, "" or with a trailing slash
}

// repository walks the tree at root. The repositories nested in it go to
// w.repos, the tree itself is returned.
func (w *walker) repository(root, name, prefix string, entries []fs.DirEntry) *model.Repo {
	repo := &model.Repo{Name: name}
	w.places[repo] = place{root: root, shown: pathpkg.Join(filepath.ToSlash(w.arg), prefix)}
	t := &tree{repo: repo, root: root, prefix: prefix, git: map[string]*pathmatch.Ignore{}}
	repo.Read = t.read
	if own := w.ignoreFile(t, "", IgnoreFile, entries); own != nil {
		t.own = append(t.own, own)
	}
	t.own = append(t.own, w.extra)
	w.walk(t, "", entries, nil, false)
	slices.Sort(repo.Files)
	return repo
}

// walk collects the files of one directory and descends. dir is "" or ends in
// a slash. Below a directory that .gitignore excludes (excluded is true) it
// only looks for nested repositories: that file speaks for its own repository,
// and one that keeps clones in an ignored directory is common.
func (w *walker) walk(t *tree, dir string, entries []fs.DirEntry, git gitignores, excluded bool) {
	if !excluded {
		if ignore := w.ignoreFile(t, dir, ".gitignore", entries); ignore != nil {
			git = append(slices.Clip(git), gitignore{dir: dir, ignore: ignore})
			t.git[dir] = ignore
		}
	}
	for _, entry := range entries {
		path := dir + entry.Name()
		switch {
		case entry.IsDir():
			w.directory(t, path, git, excluded)
		case !excluded:
			w.file(t, path, entry.Type(), git)
		}
	}
}

// file records one entry that is not a directory.
func (w *walker) file(t *tree, path string, mode fs.FileMode, git gitignores) {
	if dir := nestedRepository(path); dir != "" && mode.IsRegular() && !t.ignores(path, false, git) {
		w.warnings = append(w.warnings, model.Warning{
			Code: model.NoteNested, Repo: t.repo.Name, File: dir,
			Message: "looks like a repository of its own; pass it as an argument to apply its workflows and CODEOWNERS",
		})
	}
	classified := model.Classify(path) != model.FileNone
	switch {
	case mode.IsRegular() && classified && !t.ignores(path, false, git):
		t.repo.Files = append(t.repo.Files, path)
	case mode&fs.ModeSymlink != 0 && !model.SkippedDir(path) && !t.ignores(path, false, git) && (classified || t.isDir(path)):
		// Never followed: it can leave the repository or loop. What it hides must not go unsaid.
		w.warnings = append(w.warnings, model.Warning{
			Code: model.NoteSymlink, Repo: t.repo.Name, File: path, Message: "symbolic link not followed",
		})
	}
}

// nestedRepository returns the directory below the root that the workflow or
// the .github/CODEOWNERS file at path would belong to, or "". GitHub reads
// them at the root of a repository only, and so do the extractors.
func nestedRepository(path string) string {
	i := strings.LastIndex(path, "/.github/")
	if i < 0 {
		return ""
	}
	if t := model.Classify(path[i+1:]); t != model.FileWorkflow && t != model.FileMeta {
		return ""
	}
	return path[:i]
}

// isDir follows a symbolic link.
func (t *tree) isDir(path string) bool {
	info, err := os.Stat(filepath.Join(t.root, filepath.FromSlash(path)))
	return err == nil && info.IsDir()
}

// directory descends into one sub-directory unless it is never scanned or an
// ignore file of this tool excludes it.
func (w *walker) directory(t *tree, path string, git gitignores, excluded bool) {
	if model.SkippedDir(path) {
		return
	}
	ignored, matched := t.own.decide(path, true)
	if ignored {
		if !excluded && !git.ignores(path, true) {
			w.codeowners(t, path, git)
		}
		return
	}
	excluded = excluded || !matched && git.ignores(path, true)

	full := filepath.Join(t.root, filepath.FromSlash(path))
	entries, err := os.ReadDir(full)
	if err != nil && !excluded {
		w.warnings = append(w.warnings, model.Warning{
			Code: model.WarnRead, Repo: t.repo.Name, File: path, Message: "cannot read directory: " + listedCause(err).Error(),
		})
	}
	if isRepository(entries) {
		name := pathpkg.Join(t.prefix, path)
		w.repos = append(w.repos, w.repository(full, name, name, entries))
		return
	}
	w.walk(t, path+"/", entries, git, excluded)
}

// codeowners collects the CODEOWNERS file of a directory that is not scanned:
// leaving out "docs/" must not lose the owners of everything else.
func (w *walker) codeowners(t *tree, dir string, git gitignores) {
	path := dir + "/CODEOWNERS"
	if model.Classify(path) != model.FileMeta {
		return
	}
	// The error is not reported: nothing in an ignored directory is.
	entries, _ := os.ReadDir(filepath.Join(t.root, dir))
	if isRepository(entries) {
		return
	}
	for _, entry := range entries {
		if entry.Name() == "CODEOWNERS" && !entry.IsDir() {
			w.file(t, path, entry.Type(), git)
		}
	}
}

// ignoreFile reads the ignore file called name if the directory has one.
func (w *walker) ignoreFile(t *tree, dir, name string, entries []fs.DirEntry) *pathmatch.Ignore {
	if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == name && e.Type().IsRegular() }) {
		return nil
	}
	content, err := readFile(t.root, dir+name)
	if err != nil {
		warning := model.ReadWarning(dir+name, err)
		warning.Repo = t.repo.Name
		w.warnings = append(w.warnings, warning)
		return nil
	}
	return pathmatch.ParseIgnore(content)
}

// ignores decides about a path whose parent directories are not ignored. The
// files that say who owns what and what to ignore are beyond t.own.
func (t *tree) ignores(path string, isDir bool, git gitignores) bool {
	ignored, matched := t.own.decide(path, isDir)
	if matched && (!ignored || isDir || model.Classify(path) != model.FileMeta) {
		return ignored
	}
	return git.ignores(path, isDir)
}
