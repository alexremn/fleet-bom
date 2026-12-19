// SPDX-License-Identifier: Apache-2.0

package scan_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan"
)

func TestArgumentThatIsARepositoryIsNamedByItsDirectory(t *testing.T) {
	root := tree(t, map[string]string{".git/HEAD": "", "b.yaml": "", "a/Dockerfile": "", "README.md": ""})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"fleet"}, map[string][]string{"fleet": {"a/Dockerfile", "b.yaml"}})
}

func TestRepositoriesBelowAnArgumentAreNamedByTheirRelativePath(t *testing.T) {
	root := tree(t, map[string]string{
		"web/.git/HEAD": "", "web/package.json": "", "team-a/api/.git/HEAD": "", "team-a/api/go.mod": "", "empty/.git/HEAD": "",
	})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"empty", "team-a/api", "web"},
		map[string][]string{"team-a/api": {"go.mod"}, "web": {"package.json"}})
}

func TestNestedRepositoryIsItsOwnAndLeavesTheOuterOne(t *testing.T) {
	root := tree(t, map[string]string{
		".git/HEAD": "", "go.mod": "",
		// a submodule and a worktree have a .git file
		"modules/lib/.git": "gitdir: ../../.git/modules/lib\n", "modules/lib/go.mod": "", "modules/lib/sub/Dockerfile": "",
	})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"fleet", "modules/lib"},
		map[string][]string{"fleet": {"go.mod"}, "modules/lib": {"go.mod", "sub/Dockerfile"}})
}

func TestFilesOutsideEveryRepositoryFormOneMore(t *testing.T) {
	root := tree(t, map[string]string{"api/.git/HEAD": "", "api/go.mod": "", "shared/app.yaml": "", "Dockerfile": ""})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"api", "fleet"},
		map[string][]string{"api": {"go.mod"}, "fleet": {"Dockerfile", "shared/app.yaml"}})
}

func TestNoLooseRepositoryWithoutClassifiedFiles(t *testing.T) {
	root := tree(t, map[string]string{"api/.git/HEAD": "", "notes.txt": ""})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"api"}, nil)
}

func TestSeveralArgumentsAreSortedByName(t *testing.T) {
	root := tree(t, map[string]string{"web/.git/HEAD": "", "api/.git/HEAD": ""})
	wantRepos(t, discover(t, scan.Options{}, filepath.Join(root, "web"), filepath.Join(root, "api")), []string{"api", "web"}, nil)
}

func TestNoArgumentMeansTheWorkingDirectory(t *testing.T) {
	root := tree(t, map[string]string{".git/HEAD": "", "go.mod": "module x"})
	t.Chdir(root)
	repos := discover(t, scan.Options{})
	wantRepos(t, repos, []string{"fleet"}, map[string][]string{"fleet": {"go.mod"}})

	t.Chdir(t.TempDir())
	if data, err := repos[0].Read("go.mod"); err != nil || string(data) != "module x" {
		t.Errorf("Read after a change of directory = %q, %v", data, err)
	}
}

func TestTwoRepositoriesWithOneNameAreAnErrorWithAdviceThatWorks(t *testing.T) {
	root := tree(t, map[string]string{"a/api/.git/HEAD": "", "b/api/.git/HEAD": "", "foo/.git/HEAD": "", "foo/foo/.git/HEAD": ""})
	t.Chdir(root)
	const same = `two scanned directories are both named "api" (`
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"a", "b"}, same + `a/api and b/api); scan a directory above both instead`},
		{[]string{"a/api", "b/api"}, same + `a/api and b/api); scan a directory above both instead`},
		{[]string{"foo"}, `two scanned directories are both named "foo" (foo and foo/foo); scan a directory above both instead`},
		{[]string{"a/api", "./a/api/"}, `"a/api" is scanned twice; pass it once`},
		{[]string{"a", "a/api"}, `"a/api" is scanned twice; pass it once`},
	} {
		_, _, err := scan.Discover(c.args, scan.Options{})
		if err == nil || err.Error() != c.want {
			t.Errorf("%q: error = %v\nwant %s", c.args, err, c.want)
		}
	}
	// the advice, followed
	wantRepos(t, discover(t, scan.Options{}, "."), []string{"a/api", "b/api", "foo", "foo/foo"}, nil)
}

func TestUnusableArgumentIsAnError(t *testing.T) {
	root := tree(t, map[string]string{"go.mod": ""})
	for _, arg := range []string{filepath.Join(root, "go.mod"), filepath.Join(root, "missing"), ""} {
		if _, _, err := scan.Discover([]string{arg}, scan.Options{}); err == nil {
			t.Errorf("argument %q must be an error", arg)
		}
	}
}

func TestRepositoryInAGitignoredDirectoryIsStillFound(t *testing.T) {
	// a workspace repository that ignores the clones it manages
	root := tree(t, map[string]string{
		".git/HEAD": "", ".gitignore": "/repos/\n", "repos/api/.git/HEAD": "", "repos/api/go.mod": "", "repos/loose.yaml": "",
	})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"fleet", "repos/api"}, map[string][]string{"repos/api": {"go.mod"}})
}

func TestIgnoreFileExcludesARepositoryBelowIt(t *testing.T) {
	root := tree(t, map[string]string{
		".fleet-bom-ignore": "/legacy/\n", "legacy/.git/HEAD": "", "legacy/go.mod": "", "api/.git/HEAD": "", "api/go.mod": "",
	})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"api", "fleet"},
		map[string][]string{"api": {"go.mod"}, "fleet": {".fleet-bom-ignore"}})
}

func TestReadRefusesAFileAboveTheLimit(t *testing.T) {
	root := tree(t, map[string]string{".git/HEAD": "", "ok.yaml": "", "big.yaml": ""})
	for name, size := range map[string]int64{"ok.yaml": model.MaxFileSize, "big.yaml": model.MaxFileSize + 1} {
		if err := os.Truncate(filepath.Join(root, name), size); err != nil {
			t.Fatal(err)
		}
	}
	repo := discover(t, scan.Options{}, root)[0]
	if data, err := repo.Read("ok.yaml"); err != nil || len(data) != model.MaxFileSize {
		t.Errorf("a file at the limit: %d bytes, %v", len(data), err)
	}
	_, err := repo.Read("big.yaml")
	if w := model.ReadWarning("big.yaml", err); err == nil || w.Code != model.WarnTooLarge {
		t.Errorf("a file above the limit: error %v, warning %v", err, w)
	}
}

func TestReadDoesNotFollowALinkOutOfTheRepository(t *testing.T) {
	root := tree(t, map[string]string{"secret": "s", "repo/.git/HEAD": "", "repo/app.yaml": ""})
	repo := discover(t, scan.Options{}, filepath.Join(root, "repo"))[0]
	link := filepath.Join(root, "repo", "app.yaml")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../secret", link); err != nil {
		t.Fatal(err)
	}
	data, err := repo.Read("app.yaml")
	if err == nil {
		t.Fatalf("read %q through the link", data)
	}
	if w := model.ReadWarning("app.yaml", err); strings.Contains(w.Message, root) {
		t.Errorf("the warning shows an absolute path: %s", w.Message)
	}
}

func TestListedFileThatCannotBeFoundGetsAnExplanation(t *testing.T) {
	// Docker's file sharing on macOS says "no such file" for a file without read permission.
	root := tree(t, map[string]string{".git/HEAD": "", "app.yaml": ""})
	repo := discover(t, scan.Options{}, root)[0]
	if err := os.Remove(filepath.Join(root, "app.yaml")); err != nil {
		t.Fatal(err)
	}
	_, err := repo.Read("app.yaml")
	want := "cannot read file: listed in its directory but not accessible: no permission, or removed during the scan"
	if w := model.ReadWarning("app.yaml", err); w.Code != model.WarnRead || w.Message != want {
		t.Errorf("warning = %+v, want the message %q", w, want)
	}
}

func TestUnreadableFileIsReportedWithItsCause(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	root := tree(t, map[string]string{".git/HEAD": "", "app.yaml": ""})
	if err := os.Chmod(filepath.Join(root, "app.yaml"), 0); err != nil {
		t.Fatal(err)
	}
	_, err := discover(t, scan.Options{}, root)[0].Read("app.yaml")
	if w := model.ReadWarning("app.yaml", err); w.Message != "cannot read file: permission denied" {
		t.Errorf("message = %q", w.Message)
	}
}

func TestArgumentWithoutASupportedFileIsANoteWhenOthersHaveSome(t *testing.T) {
	root := tree(t, map[string]string{
		"api/.git/HEAD": "", "api/go.mod": "", "notes/README.md": "", "cloned/.git/HEAD": "", "owners/CODEOWNERS": "",
		"clones/web/.git/HEAD": "", "clones/web/package.json": "",
	})
	t.Chdir(root)
	_, warnings, err := scan.Discover([]string{"api", "notes", "cloned", "owners", "clones"}, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var want []model.Warning
	for _, name := range []string{"cloned", "notes", "owners"} {
		want = append(want, model.Warning{Code: model.NoteEmpty, Repo: name, Message: "this argument holds no supported file"})
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %v\nwant %v", warnings, want)
	}

	// alone it is the caller's to report
	if _, warnings, err = scan.Discover([]string{"notes", "cloned"}, scan.Options{}); err != nil || len(warnings) > 0 {
		t.Errorf("warnings = %v, error = %v", warnings, err)
	}
}
