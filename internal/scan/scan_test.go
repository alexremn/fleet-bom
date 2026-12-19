// SPDX-License-Identifier: Apache-2.0

package scan_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan"
)

// tree writes files below a new directory named "fleet" and returns it.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "fleet")
	if err := os.Mkdir(root, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		write(t, filepath.Join(root, name), content)
	}
	return root
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// discover fails the test on an error or a warning.
func discover(t *testing.T, opts scan.Options, paths ...string) []*model.Repo {
	t.Helper()
	repos, warnings, err := scan.Discover(paths, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	return repos
}

// wantRepos compares "name" to the files of each repository, in order.
func wantRepos(t *testing.T, repos []*model.Repo, names []string, files map[string][]string) {
	t.Helper()
	var got []string
	for _, r := range repos {
		got = append(got, r.Name)
	}
	if !slices.Equal(got, names) {
		t.Fatalf("repositories = %q, want %q", got, names)
	}
	for _, r := range repos {
		if !slices.Equal(r.Files, files[r.Name]) {
			t.Errorf("files of %s = %q, want %q", r.Name, r.Files, files[r.Name])
		}
	}
}

// memRepo is a repository held in memory.
func memRepo(name string, files map[string]string) *model.Repo {
	r := &model.Repo{Name: name, Read: func(path string) ([]byte, error) {
		content, ok := files[path]
		if !ok {
			return nil, os.ErrNotExist
		}
		return []byte(content), nil
	}}
	for f := range files {
		r.Files = append(r.Files, f)
	}
	slices.Sort(r.Files)
	return r
}
