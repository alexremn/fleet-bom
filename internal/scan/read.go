// SPDX-License-Identifier: Apache-2.0

package scan

import (
	"errors"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// read is model.Repo.Read. An extractor may ask for a file that the walk did
// not collect, because a Terraform module names it. The module is not trusted:
// such a path must not reach what the walk stays out of.
func (t *tree) read(path string) ([]byte, error) {
	path = pathpkg.Clean(path)
	if !t.repo.Has(path) {
		if err := t.check(path); err != nil {
			return nil, err
		}
	}
	return readFile(t.root, path)
}

// check says why a path must not be read. It follows the names that the
// directories list, byte for byte: a file system that ignores case or Unicode
// form opens other spellings as well, and those would pass the ignore rules.
func (t *tree) check(path string) error {
	if model.SkippedDir(strings.ToLower(pathpkg.Dir(path))) {
		return model.ErrIgnored
	}
	isMeta := model.Classify(path) == model.FileMeta
	var git gitignores
	for dir := ""; ; {
		if ignore := t.git[dir]; ignore != nil {
			git = append(git, gitignore{dir: dir, ignore: ignore})
		}
		name, _, isDir := strings.Cut(path[len(dir):], "/")
		current := dir + name
		if !isMeta && t.ignores(current, isDir, git) {
			return model.ErrIgnored
		}
		mode, err := t.listed(dir, name)
		switch {
		case err != nil:
			return err
		case mode&fs.ModeSymlink != 0:
			return errors.New("symbolic link not followed")
		case !isDir && !mode.IsRegular():
			return errors.New("not a regular file")
		case !isDir:
			return nil
		}
		dir = current + "/"
	}
}

// listed returns the type of one entry of dir, which must belong to this
// repository.
func (t *tree) listed(dir, name string) (fs.FileMode, error) {
	entries, err := os.ReadDir(filepath.Join(t.root, filepath.FromSlash(dir)))
	if err != nil {
		return 0, cause(err)
	}
	if dir != "" && isRepository(entries) {
		return 0, errors.New("file belongs to a nested repository")
	}
	i := slices.IndexFunc(entries, func(e fs.DirEntry) bool { return e.Name() == name })
	if i < 0 {
		return 0, fs.ErrNotExist
	}
	return entries[i].Type(), nil
}
