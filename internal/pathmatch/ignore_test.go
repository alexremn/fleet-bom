// SPDX-License-Identifier: Apache-2.0

package pathmatch_test

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/pathmatch"
)

func TestLastMatchingLineDecides(t *testing.T) {
	ig := pathmatch.ParseIgnore([]byte("*.yaml\n!keep.yaml\n/a/keep.yaml\n"))
	for path, want := range map[string][2]bool{
		"x.yaml":      {true, true},
		"keep.yaml":   {false, true},
		"a/keep.yaml": {true, true},
		"x.txt":       {false, false},
	} {
		if ignored, matched := ig.Decide(path, false); [2]bool{ignored, matched} != want {
			t.Errorf("%s: ignored, matched = %v, %v; want %v", path, ignored, matched, want)
		}
	}
}

func TestDecideLooksAtThePathItselfNotAtItsParents(t *testing.T) {
	// "*" then "!*/" is the usual allow-list: the directory is let in, its files are not.
	ig := pathmatch.ParseIgnore([]byte("*\n!*/\n"))
	if ignored, _ := ig.Decide("a", true); ignored {
		t.Error("the directory must not be ignored")
	}
	if ignored, _ := ig.Decide("a/x.yaml", false); !ignored {
		t.Error("the file must be ignored")
	}
}

func TestCommentsBlankLinesAndWindowsLineEndings(t *testing.T) {
	ig := pathmatch.ParseIgnore([]byte("\ufeffbom\r\n\r\n# comment\r\n#x\na.yaml\r\n[bad\nlast"))
	for path, want := range map[string]bool{
		"bom": true, "a.yaml": true, "last": true, "# comment": false, "#x": false, "": false, "[bad": false,
	} {
		if ignored, _ := ig.Decide(path, false); ignored != want {
			t.Errorf("%q ignored = %v, want %v", path, ignored, want)
		}
	}
}

// gitRepo is an empty repository holding the files, or a skipped test.
func gitRepo(t *testing.T, files []string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git(t, dir, nil, "init", "-q")
	for _, f := range files {
		full := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func git(t *testing.T, dir string, stdin []byte, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.ignorecase=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.Output()
	// check-ignore exits with 1 when no path is ignored.
	if exit := (*exec.ExitError)(nil); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// ignoredByUs walks from the top down, as every caller of Decide does.
func ignoredByUs(ig *pathmatch.Ignore, path string) bool {
	for i, c := range path {
		if c == '/' {
			if ignored, _ := ig.Decide(path[:i], true); ignored {
				return true
			}
		}
	}
	ignored, _ := ig.Decide(path, false)
	return ignored
}

// prefixBug finds the one form that git before 2.52 reads against its manual:
// "**" that follows a literal and ends its segment, with only literals before
// it. TestDoubleAsteriskInsideASegmentIsASingleOne pins what it means.
var prefixBug = regexp.MustCompile(`(?m)^!?[^*?\[\\\n]*[^*?\[\\\n/]\*\*+(?:\\?/| *\r?$)`)

func hasPrefixBug(t *testing.T, dir string) bool {
	t.Helper()
	return slices.Contains(ignoredByGit(t, dir, []string{"foobar"}, "foo**/bar\n"), "foobar")
}

func ignoredByGit(t *testing.T, dir string, files []string, content string) []string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	out := git(t, dir, []byte(strings.Join(files, "\x00")), "check-ignore", "--no-index", "-z", "--stdin")
	return strings.Split(out, "\x00")
}

func compareWithGit(t *testing.T, dir string, files []string, content string) {
	t.Helper()
	byGit := ignoredByGit(t, dir, files, content)
	ig := pathmatch.ParseIgnore([]byte(content))
	for _, f := range files {
		if want, got := slices.Contains(byGit, f), ignoredByUs(ig, f); got != want {
			t.Errorf(".gitignore %q, %q: ignored = %v, git says %v", content, f, got, want)
		}
	}
}

var treeFiles = []string{
	"a", "b", "ab", "abc", "c/a", "c/b", "c/ab", "c/a-b", "d/a/b", "d/ab/b", "d/a/c/b", "d/a/b.c/a", "d/c/a/b/c",
	"d/abb/c/b", "foo/a", "foo/bar/a", "foo/bar/b", "foo/baz/bar/a", "foob/ar/b", "#a", "!a", "a b", "a ", "c/a ", "[a]", "-", "]",
	`a\`, "a*b", "\u00e9", "c/\u00e9/a", "e.yaml", "c/e.yaml", "foo/bar/e.yaml", "c/.x", ".x/a", "1", "A",
}

func TestAwkwardIgnoreFilesAgreeWithGit(t *testing.T) {
	dir := gitRepo(t, treeFiles)
	old := hasPrefixBug(t, dir)
	for _, content := range []string{
		"*\n!*/\n!*.yaml\n", "/*\n!/foo\n/foo/*\n!/foo/bar\n", "foo/\n!foo/bar/a\n", "foo/*\n!foo/bar/\n",
		"foo/**\n!foo/**/\n!foo/**/a\n", "*.yaml\n!foo/\n", "**/a\n", "a/**\n", "d/**/b\n", "d/a/**/\n", "**/\n", "**\n!a\n",
		"/**\n", "/**/a\n", "***/a\n", "d/***/b\n", "d/a**\n", "d/a**/b\n", "d/**b\n", "d/**b/c\n", "*a**/b\n", "**/**/b\n", `d/**\/b`,
		`d\/a`, `d/\a`, `\a`, `a\`, `a\\`, `foo\/`, "a \n", "a\\ \n", "a\\  \n", `a\\ `, "a\t\n", " a\n", "a\r\n", "a b\r\n", "\r\n",
		"\\#a\n", "#a\n", "\\!a\n", "!!a\n", "!a\n", "!\n", "/\n", "//\n", "//a\n", "c//a\n", "c/a//\n", "foo//\n", "./a\n", "c/./a\n",
		"[a]\n", "[!a]\n", "[^a]\n", "[a-b]\n", "[b-a]\n", "[]]\n", "[]-]\n", "[a\n", "[]\n", "[!]\n", "[!]a]\n", "[a-]\n", "[-a]\n",
		"[[:alpha:]]\n", "[[:upper:]]\n", "[[:digit:]a]\n", "[[:nope:]]\n", "[[:alpha]\n", "[[:a]\n", `[\]]`, `[\a-b]`, `[a-\b]`, `[a\`, "\\[a]\n",
		"c[/]a\n", "c[!x]a\n", "c?a\n", "c/[!x]*\n", "?\n", "??\n", "*\\**\n", "\ufeffa\n", "c\n!c\n", "c/\n!c/a\n", "/c/a\nc/b/\n",
	} {
		if old && prefixBug.MatchString(content) {
			continue
		}
		compareWithGit(t, dir, treeFiles, content)
	}
}

func TestRandomIgnoreFilesAgreeWithGit(t *testing.T) {
	dir := gitRepo(t, treeFiles)
	old := hasPrefixBug(t, dir)
	tokens := []string{"a", "b", "c", "d", "foo", "bar", "/", "/", "/", "*", "*", "**", "**/", "/**", "?", "[ab]", "[!a]", "[a-c]", "!", `\`, " ", "\n", "\n!", ".", "-", "e.yaml"}
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed seed keeps the test repeatable
	for range 600 {
		var content strings.Builder
		for range 1 + random.IntN(8) {
			content.WriteString(tokens[random.IntN(len(tokens))])
		}
		if old && prefixBug.MatchString(content.String()) {
			continue
		}
		compareWithGit(t, dir, treeFiles, content.String())
	}
}
