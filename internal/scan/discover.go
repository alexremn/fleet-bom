// SPDX-License-Identifier: Apache-2.0

// Package scan finds repositories on disk, filters their files, runs the
// extractors and attributes owners.
package scan

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/pathmatch"
)

// Options configure file selection.
type Options struct {
	ExtraIgnore []byte // content of --ignore-file; nil when not given
}

// Discover walks the given directories and returns one Repo per repository
// found, sorted by name. No path means the working directory. The error is
// non-nil only for unusable arguments.
func Discover(paths []string, opts Options) ([]*model.Repo, []model.Warning, error) {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	w := &walker{extra: pathmatch.ParseIgnore(opts.ExtraIgnore), places: map[*model.Repo]place{}}
	var empty []model.Warning
	for _, path := range paths {
		name, supported, err := w.argument(path)
		if err != nil {
			return nil, nil, err
		}
		if !supported {
			empty = append(empty, model.Warning{Code: model.NoteEmpty, Repo: name, Message: "this argument holds no supported file"})
		}
	}
	// When all of them are empty there is no scan; that is the caller's to report.
	if len(empty) < len(paths) {
		w.warnings = append(w.warnings, empty...)
	}
	slices.SortFunc(w.repos, func(a, b *model.Repo) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(w.places[a].shown, w.places[b].shown))
	})
	if err := w.uniqueNames(); err != nil {
		return nil, nil, err
	}
	return w.repos, model.SortWarnings(w.warnings), nil
}

// uniqueNames expects w.repos to be sorted.
func (w *walker) uniqueNames() error {
	for i := 1; i < len(w.repos); i++ {
		a, b := w.places[w.repos[i-1]], w.places[w.repos[i]]
		switch name := w.repos[i].Name; {
		case name != w.repos[i-1].Name:
		case a.root == b.root:
			return fmt.Errorf("%q is scanned twice; pass it once", b.shown)
		default:
			return fmt.Errorf("two scanned directories are both named %q (%s and %s); scan a directory above both instead",
				name, a.shown, b.shown)
		}
	}
	return nil
}

// argument collects the repositories at and below one directory. It returns the
// name of that directory and whether an extractor reads any file found there.
func (w *walker) argument(path string) (name string, supported bool, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, fmt.Errorf("cannot scan %q: %w", path, cause(err))
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("cannot scan %q: not a directory", path)
	}
	root, err := filepath.Abs(path)
	if err != nil {
		return "", false, fmt.Errorf("cannot scan %q: %w", path, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", false, fmt.Errorf("cannot scan %q: %w", path, cause(err))
	}
	// Without a .git entry this is the repository of the files outside every other one.
	w.arg = path
	first := len(w.repos)
	repo := w.repository(root, filepath.Base(root), "", entries)
	if isRepository(entries) || len(repo.Files) > 0 {
		w.repos = append(w.repos, repo)
	}
	return repo.Name, slices.ContainsFunc(w.repos[first:], hasSupportedFile), nil
}

// hasSupportedFile does not count the files that only say something about others.
func hasSupportedFile(repo *model.Repo) bool {
	return slices.ContainsFunc(repo.Files, func(path string) bool {
		t := model.Classify(path)
		return t != model.FileMeta && t != model.FileTerraformVars
	})
}

// isRepository looks for ".git": a directory, or the file that a worktree and
// a submodule have.
func isRepository(entries []fs.DirEntry) bool {
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == ".git" })
}

// readFile reads one file of a repository. It refuses a path that leaves root
// through a symbolic link and a file above model.MaxFileSize.
func readFile(root, path string) ([]byte, error) {
	f, err := os.OpenInRoot(root, filepath.FromSlash(path))
	if err != nil {
		return nil, listedCause(err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, model.MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > model.MaxFileSize {
		return nil, model.ErrTooLarge
	}
	return data, nil
}

// listedCause is the cause for something that its directory has just listed.
// "No such file" would send the user looking for a missing file: Docker's file
// sharing on macOS answers that for one without read permission.
func listedCause(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("listed in its directory but not accessible: no permission, or removed during the scan")
	}
	return cause(err)
}

// cause drops the path from a path error: messages never show an absolute one.
func cause(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
