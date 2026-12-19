// SPDX-License-Identifier: Apache-2.0

package pathmatch_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/pathmatch"
)

// row is one pattern with the paths it selects and those it does not. A path
// that ends in "/" is a directory.
type row struct {
	pattern  string
	selects  []string
	excludes []string
}

func check(t *testing.T, dialect pathmatch.Dialect, rows []row) {
	t.Helper()
	for _, r := range rows {
		p, err := pathmatch.Compile(r.pattern, dialect)
		if err != nil {
			t.Errorf("Compile(%q): %v", r.pattern, err)
			continue
		}
		for want, paths := range map[bool][]string{true: r.selects, false: r.excludes} {
			for _, path := range paths {
				name, isDir := strings.CutSuffix(path, "/")
				if got := p.Match(name, isDir); got != want {
					t.Errorf("%q against %q = %v, want %v", r.pattern, path, got, want)
				}
			}
		}
	}
}

func TestPatternWithoutASlashMatchesAtAnyDepth(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"frotz", []string{"frotz", "a/frotz", "a/frotz/", "frotz/x", "a/frotz/b/x"}, []string{"frotzy", "afrotz", "a/xfrotz"}},
		{"*.log", []string{"a.log", "x/a.log", ".log", "dir.log/x"}, []string{"a.logs", "log"}},
		{"foo.*", []string{"foo.a", "x/foo.", "foo.d/x"}, []string{"foo", "xfoo.a"}},
		{"a?c", []string{"abc", "x/a-c"}, []string{"ac", "abbc", "a/c"}},
	})
}

func TestPatternWithAnInnerOrLeadingSlashIsAnchored(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"doc/frotz", []string{"doc/frotz", "doc/frotz/x"}, []string{"a/doc/frotz", "doc/frotz2"}},
		{"/frotz", []string{"frotz", "frotz/x"}, []string{"a/frotz"}},
		{"/*.c", []string{"cat.c"}, []string{"mozilla-sha1/sha1.c"}},
		{"foo/*", []string{"foo/test.json", "foo/bar/", "foo/bar/hello.c"}, []string{"foo", "foo/", "a/foo/b"}},
		{"foo/*.c", []string{"foo/a.c"}, []string{"foo/b/a.c"}},
		{"a/?/c", []string{"a/b/c"}, []string{"a/bb/c", "a//c"}},
	})
}

func TestTrailingSlashMatchesDirectoriesOnly(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"frotz/", []string{"frotz/", "a/frotz/", "frotz/x", "a/frotz/b/x"}, []string{"frotz", "a/frotz"}},
		{"doc/frotz/", []string{"doc/frotz/", "doc/frotz/x"}, []string{"doc/frotz", "a/doc/frotz/"}},
		{"/build/", []string{"build/", "build/x"}, []string{"build", "a/build/x"}},
	})
}

func TestDoubleAsteriskCrossesDirectories(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"**/foo", []string{"foo", "a/foo", "a/b/foo", "a/foo/x"}, []string{"afoo", "a/xfoo"}},
		{"**/foo/bar", []string{"foo/bar", "a/foo/bar"}, []string{"foo/x/bar"}},
		{"abc/**", []string{"abc/x", "abc/x/y", "abc/d/"}, []string{"abc", "abc/", "x/abc/y"}},
		{"a/**/b", []string{"a/b", "a/x/b", "a/x/y/b"}, []string{"ab", "a/xb", "c/a/b"}},
		{"x/a**b", []string{"x/ab", "x/acb"}, []string{"y/ab"}},
		{"**", []string{"a", "a/b"}, nil},
		{"**/", []string{"a/", "a/b"}, []string{"a"}},
	})
}

// git before 2.52 got this wrong after a literal prefix: "foo**/bar" ignored "foobar".
func TestDoubleAsteriskInsideASegmentIsASingleOne(t *testing.T) {
	rows := []row{
		{"foo**/bar", []string{"foo/bar", "foox/bar", "foo/bar/x"}, []string{"foobar", "foo/x/bar", "foox/y/bar"}},
		{"/a**/b", []string{"a/b", "ax/b"}, []string{"ab", "a/c/b"}},
		{"d/a**/b", []string{"d/a/b", "d/ab/b"}, []string{"d/a/c/b", "d/abb/c/b", "d/ab"}},
		{"d/a**", []string{"d/a", "d/ab", "d/ab/c"}, []string{"d/b", "d/b/a"}},
		{"a***/b", []string{"ax/b"}, []string{"ab", "a/c/b"}},
	}
	check(t, pathmatch.Gitignore, append(rows, row{"a**/b[!a]", []string{"a/bc"}, []string{"abc"}}))
	check(t, pathmatch.Codeowners, rows)
}

func TestCharacterClassesInGitignore(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"[a-c]x", []string{"ax", "d/cx"}, []string{"dx", "-x"}},
		{"[!a-c]x", []string{"dx"}, []string{"ax", "x"}},
		{"[^a]x", []string{"bx"}, []string{"ax"}},
		{"[]-]x", []string{"]x", "-x"}, []string{"ax"}},
		{"[[:digit:]]x", []string{"1x"}, []string{"ax", ":x"}},
		{`[\]a]x`, []string{"]x", "ax"}, []string{`\x`}},
		{"a[!b]c", []string{"axc"}, []string{"a/c"}},
	})
}

func TestBackslashMakesTheNextCharacterLiteral(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{`\#x`, []string{"#x"}, []string{`\#x`, "x"}},
		{`\!x`, []string{"!x"}, []string{"x"}},
		{`a\*b`, []string{"a*b"}, []string{"axb"}},
		{`x\ `, []string{"x "}, []string{"x"}},
		{`a.b+(c)`, []string{"a.b+(c)"}, []string{"axb+(c)"}},
	})
}

func TestTrailingSpacesAreDropped(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"foo  ", []string{"foo"}, []string{"foo  "}},
		{"foo/ ", []string{"foo/"}, []string{"foo"}},
		{`foo\\ `, []string{`foo\`}, []string{`foo\ `}},
	})
}

func TestWildcardsWorkOnBytesLikeGit(t *testing.T) {
	check(t, pathmatch.Gitignore, []row{
		{"caf?", nil, []string{"caf\u00e9"}},
		{"caf*", []string{"caf\u00e9", "caf\xff"}, nil},
		{"caf\xff*", []string{"caf\xffx"}, []string{"cafx"}},
	})
}

func TestPatternThatCanNeverMatchIsAnError(t *testing.T) {
	for _, pattern := range []string{"", "   ", "/", "!", "!/", `foo\`, "a[b", "[[:nope:]]"} {
		if _, err := pathmatch.Compile(pattern, pathmatch.Gitignore); err == nil {
			t.Errorf("Compile(%q) must fail", pattern)
		}
	}
}

// The rows follow the example file of GitHub's "About code owners".
func TestCodeownersExamplesOfGitHub(t *testing.T) {
	check(t, pathmatch.Codeowners, []row{
		{"*", []string{"a", "a/b/c"}, nil},
		{"*.js", []string{"a.js", "x/y/a.js"}, []string{"a.jsx"}},
		{"/build/logs/", []string{"build/logs/a", "build/logs/x/a"}, []string{"build/logs", "x/build/logs/a"}},
		{"docs/*", []string{"docs/getting-started.md"}, []string{"docs/build-app/troubleshooting.md", "x/docs/a.md"}},
		{"apps/", []string{"apps/a", "x/apps/y/a"}, []string{"apps", "myapps/a"}},
		{"/docs/", []string{"docs/a", "docs/x/a"}, []string{"x/docs/a"}},
		{"**/logs", []string{"build/logs/a", "scripts/logs/a", "deeply/nested/logs/a", "logs/a"}, []string{"logs2/a"}},
		{"/apps/github", []string{"apps/github", "apps/github/x/a"}, []string{"apps/a", "x/apps/github"}},
	})
}

func TestCodeownersSingleAsteriskDirectoryOwnsEverythingBelowIt(t *testing.T) {
	check(t, pathmatch.Codeowners, []row{
		{"services/*/", []string{"services/api/Dockerfile", "services/api/x/a"}, []string{"services/README"}},
		{"services/**", []string{"services/a", "services/api/x/a"}, nil},
		{"/*", []string{"a"}, []string{"a/b"}},
	})
}

func TestCodeownersHasNoNegationAndNoClasses(t *testing.T) {
	check(t, pathmatch.Codeowners, []row{
		{"!a", []string{"!a"}, []string{"a", "b"}},
		{"[ab]", []string{"[ab]", "x/[ab]/page.tsx"}, []string{"a", "b"}},
		{`my\ dir/`, []string{"my dir/x"}, []string{"my/x"}},
	})
}
