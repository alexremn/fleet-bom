// SPDX-License-Identifier: Apache-2.0

package scan_test

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan"
)

func TestDependencyAndCacheDirectoriesAreNotScanned(t *testing.T) {
	root := tree(t, map[string]string{
		".git/x.yaml": "", "web/node_modules/x/package.json": "", "vendor/x/go.mod": "", "infra/.terraform/modules/eks/main.tf": "",
		"infra/.terragrunt-cache/x/.git/HEAD": "", "chart/charts/redis/values.yaml": "", ".github/workflows/ci.yml": "",
	})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"fleet"},
		map[string][]string{"fleet": {".github/workflows/ci.yml", "chart/charts/redis/values.yaml"}})
}

func TestSkippedSymbolicLinkThatMayHideSomethingIsANote(t *testing.T) {
	root := tree(t, map[string]string{
		".git/HEAD": "", "real/app.yaml": "", "real/notes.txt": "", ".gitignore": "/out\n", ".fleet-bom-ignore": "/quiet\n",
		"ignored/.gitignore": "*\n",
	})
	for link, target := range map[string]string{
		"dir": "real", "loop": ".", "link.yaml": "real/app.yaml", "Dockerfile": "real/notes.txt", "broken.yaml": "missing",
		"CODEOWNERS": "real/notes.txt",
		// nothing to report: not a scanned name, broken, ignored, or never scanned
		"link.txt": "real/notes.txt", "broken": "missing", "out": "real", "quiet": "real", "ignored/dir": "../real", "node_modules": "real",
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	repos, warnings, err := scan.Discover([]string{root}, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	wantRepos(t, repos, []string{"fleet"}, map[string][]string{"fleet": {".fleet-bom-ignore", "real/app.yaml"}})
	var want []model.Warning
	for _, link := range []string{"CODEOWNERS", "Dockerfile", "broken.yaml", "dir", "link.yaml", "loop"} {
		want = append(want, model.Warning{Code: model.NoteSymlink, Repo: "fleet", File: link, Message: "symbolic link not followed"})
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %v\nwant %v", warnings, want)
	}
}

func TestDirectoryOfLinkedClonesIsNotSilent(t *testing.T) {
	root := tree(t, map[string]string{"real/api/.git/HEAD": "", "links/notes.txt": ""})
	if err := os.Symlink("../real/api", filepath.Join(root, "links", "api")); err != nil {
		t.Fatal(err)
	}
	repos, warnings, err := scan.Discover([]string{filepath.Join(root, "links")}, scan.Options{})
	if err != nil || len(repos) != 0 || len(warnings) != 1 || warnings[0].Repo != "links" || warnings[0].File != "api" {
		t.Errorf("repos = %v, warnings = %v, error = %v", repos, warnings, err)
	}
}

func TestIgnoreFileKeepsCodeownersAndNothingElseOfTheDirectory(t *testing.T) {
	files := map[string]string{
		".git/HEAD": "", ".github/CODEOWNERS": "", ".github/workflows/ci.yml": "", "docs/CODEOWNERS": "", "docs/sample.yaml": "",
		"docs/nested/.git/HEAD": "", "docs/nested/a.yaml": "", "CODEOWNERS": "", "app.yaml": "",
	}
	meta := []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}
	for _, ignore := range []string{"/docs/\n.github\n/app.yaml\n", "*\n"} {
		repos := discover(t, scan.Options{ExtraIgnore: []byte(ignore)}, tree(t, files))
		if len(repos) != 1 || !slices.Equal(repos[0].Files, meta) {
			t.Errorf("--ignore-file %q leaves %q", ignore, repos[0].Files)
		}
	}
}

func TestCodeownersOfAnIgnoredNestedRepositoryIsNotTheOuterOnes(t *testing.T) {
	root := tree(t, map[string]string{".git/HEAD": "", "docs/.git": "", "docs/CODEOWNERS": "", "a.yaml": ""})
	repos := discover(t, scan.Options{ExtraIgnore: []byte("docs/\n")}, root)
	wantRepos(t, repos, []string{"fleet"}, map[string][]string{"fleet": {"a.yaml"}})
}

func TestGitignoreStillExcludesCodeowners(t *testing.T) {
	root := tree(t, map[string]string{".git/HEAD": "", ".gitignore": "/docs/\n", "docs/CODEOWNERS": "", "a.yaml": ""})
	repos := discover(t, scan.Options{ExtraIgnore: []byte("docs/\n")}, root)
	wantRepos(t, repos, []string{"fleet"}, map[string][]string{"fleet": {"a.yaml"}})
}

func TestFilesAreSortedByWholePath(t *testing.T) {
	// "a" the directory sorts before "a-b.yaml" when walking, after it as a path
	root := tree(t, map[string]string{".git/HEAD": "", "a/x.yaml": "", "a-b.yaml": "", "a.yaml": ""})
	repos := discover(t, scan.Options{}, root)
	wantRepos(t, repos, []string{"fleet"}, map[string][]string{"fleet": {"a-b.yaml", "a.yaml", "a/x.yaml"}})
	if !repos[0].Has("a/x.yaml") {
		t.Error("Has does not find a file")
	}
}

func TestIgnoreFilesApplyInOrder(t *testing.T) {
	root := tree(t, map[string]string{
		".git/HEAD":         "",
		".gitignore":        "/dist/\n*.gen.yaml\n",
		"svc/.gitignore":    "!keep.gen.yaml\n/local.yaml\n",
		".fleet-bom-ignore": "/fixtures/\n!/forced.gen.yaml\n/both.yaml\n",
		"dist/app.yaml":     "", "x.gen.yaml": "", "forced.gen.yaml": "", "svc/keep.gen.yaml": "", "svc/x.gen.yaml": "",
		"svc/local.yaml": "", "local.yaml": "", "fixtures/app.yaml": "", "both.yaml": "", "extra/app.yaml": "", "app.yaml": "",
	})
	opts := scan.Options{ExtraIgnore: []byte("extra/\n!both.yaml\n")}
	wantRepos(t, discover(t, opts, root), []string{"fleet"}, map[string][]string{
		"fleet": {".fleet-bom-ignore", "app.yaml", "both.yaml", "forced.gen.yaml", "local.yaml", "svc/keep.gen.yaml"},
	})
}

func TestIgnoreFilesOfTheOuterRepositoryDoNotReachANestedOne(t *testing.T) {
	root := tree(t, map[string]string{
		".git/HEAD": "", ".gitignore": "*.yaml\n", ".fleet-bom-ignore": "*.tf\n", "lib/.git": "", "lib/a.yaml": "", "lib/b.tf": "", "a.yaml": "",
	})
	wantRepos(t, discover(t, scan.Options{}, root), []string{"fleet", "lib"},
		map[string][]string{"fleet": {".fleet-bom-ignore"}, "lib": {"a.yaml", "b.tf"}})
}

func TestUnreadableDirectoryIsAWarning(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	root := tree(t, map[string]string{".git/HEAD": "", ".gitignore": "/data/\n", "locked/a.yaml": "", "data/a.yaml": "", "b.yaml": ""})
	for _, dir := range []string{"locked", "data"} {
		dir = filepath.Join(root, dir)
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // so that the directory can be removed
	}
	repos, warnings, err := scan.Discover([]string{root}, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	wantRepos(t, repos, []string{"fleet"}, map[string][]string{"fleet": {"b.yaml"}})
	want := []model.Warning{{Code: model.WarnRead, Repo: "fleet", File: "locked", Message: "cannot read directory: permission denied"}}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %v, want %v", warnings, want)
	}
}

func TestIgnoreFileThatCannotBeReadIsAWarning(t *testing.T) {
	root := tree(t, map[string]string{".git/HEAD": "", "svc/.gitignore": "", "a.yaml": ""})
	if err := os.Truncate(filepath.Join(root, "svc", ".gitignore"), model.MaxFileSize+1); err != nil {
		t.Fatal(err)
	}
	_, warnings, err := scan.Discover([]string{root}, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Repo != "fleet" || warnings[0].File != "svc/.gitignore" || !warnings[0].Incomplete() {
		t.Errorf("warnings = %v", warnings)
	}
}

// ignoreTree has no .gitignore, so that Filter and the walk can be compared.
var ignoreTree = []string{
	"app.yaml", "a/app.yaml", "a/b/app.yaml", "a/b/Dockerfile", "a/node_modules/x/package.json", "vendor/go.mod", "README.md",
	".github/CODEOWNERS", ".github/workflows/ci.yml", "docs/CODEOWNERS", "docs/a.yaml", "x/keep.yaml", "x/drop.yaml", "x/y/keep.yaml", "deploy/values.yaml", "deploy/charts/r/values.yaml",
}

func TestFilterGivesTheAnswerOfTheWalk(t *testing.T) {
	for _, c := range []struct{ own, extra string }{
		{"", ""},
		{"a/b/\n", ""},
		{"*\n!*/\n!keep.yaml\n", ""},
		{"x/*\n!x/keep.yaml\n", "app.yaml\n!/app.yaml\n"},
		{"/x/\n!/x/keep.yaml\n", ""},
		{"/x/\n", "!/x/\n"},
		{"docs/\n", "**/charts/\n"},
		{"/.github\n*.yaml\n", "CODEOWNERS\n.fleet-bom-ignore\n"},
		{"*\n", ""},
	} {
		files := map[string]string{".git/HEAD": "", scan.IgnoreFile: c.own}
		for _, f := range ignoreTree {
			files[f] = ""
		}
		walked := discover(t, scan.Options{ExtraIgnore: []byte(c.extra)}, tree(t, files))[0].Files
		filtered := scan.Filter(slices.Collect(maps.Keys(files)), []byte(c.own), []byte(c.extra))
		if !slices.Equal(filtered, walked) {
			t.Errorf("%+v:\nfilter %q\nwalk   %q", c, filtered, walked)
		}
	}
}

func TestNestedGitignoreFilesAgreeWithGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := tree(t, map[string]string{
		".gitignore":     "*.tmp.yaml\n/out\nlogs/\n**/cache/**\n!cache/keep.yaml\ndoc/*.yaml\n*.tf\n!important/\nsp\\ ace.yaml\n[ab]?.yaml\n",
		"svc/.gitignore": "!x.tmp.yaml\n/only-here.yaml\nsub/*\n!sub/in/\n!*.tf\nout\n", "svc/deep/.gitignore": "*\n!.gitignore\n!/ok.yaml\n",
		"logs/.gitignore": "!*\n",
	})
	for _, f := range []string{
		"a.yaml", "ab.yaml", "abc.yaml", "x.tmp.yaml", "out/a.yaml", "svc/out/a.yaml", "svc/x.tmp.yaml", "svc/y.tmp.yaml", "logs/a.yaml",
		"svc/logs/a.yaml", "cache/keep.yaml", "cache/a.yaml", "svc/cache/a.yaml", "svc/cache/b/a.yaml", "doc/a.yaml", "doc/in/a.yaml",
		"svc/doc/a.yaml", "main.tf", "svc/main.tf", "important/main.tf", "sp ace.yaml", "svc/only-here.yaml", "svc/z/only-here.yaml",
		"svc/sub/a.yaml", "svc/sub/in/a.yaml", "svc/sub/out/a.yaml", "svc/deep/ok.yaml", "svc/deep/no.yaml", "svc/deep/er/ok.yaml",
	} {
		write(t, filepath.Join(root, f), "")
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "core.ignorecase=false", "-c", "core.quotepath=false"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(bytes.TrimSuffix(out, []byte{0}))
	}
	git("init", "-q")

	var want []string
	for _, f := range strings.Split(git("ls-files", "-z", "--others", "--exclude-per-directory=.gitignore"), "\x00") {
		if model.Classify(f) != model.FileNone {
			want = append(want, f)
		}
	}
	slices.Sort(want)
	if len(want) < 5 {
		t.Fatalf("git lists only %q", want)
	}
	wantRepos(t, discover(t, scan.Options{}, root), []string{"fleet"}, map[string][]string{"fleet": want})
}

func TestDirectoryThatLooksLikeARepositoryIsANote(t *testing.T) {
	root := tree(t, map[string]string{
		".github/workflows/ci.yml": "", ".github/CODEOWNERS": "", "api/.github/workflows/ci.yml": "", "api/.github/workflows/cd.yaml": "",
		"api/.github/CODEOWNERS": "", "team/web/.github/CODEOWNERS": "", "team/web/Dockerfile": "",
		// nothing to report: no workflow, ignored, or a repository already
		"plain/.github/dependabot.yml": "", "plain/.github/workflows/README.md": "", "plain/CODEOWNERS": "",
		"old/.github/workflows/ci.yml": "", "out/.github/workflows/ci.yml": "", ".gitignore": "/out/\n",
		"lib/.git": "", "lib/.github/workflows/ci.yml": "",
	})
	_, warnings, err := scan.Discover([]string{root}, scan.Options{ExtraIgnore: []byte("/old/\n")})
	if err != nil {
		t.Fatal(err)
	}
	var want []model.Warning
	for _, dir := range []string{"api", "team/web"} {
		want = append(want, model.Warning{Code: model.NoteNested, Repo: "fleet", File: dir,
			Message: "looks like a repository of its own; pass it as an argument to apply its workflows and CODEOWNERS"})
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %v\nwant %v", warnings, want)
	}
}
