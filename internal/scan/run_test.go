// SPDX-License-Identifier: Apache-2.0

package scan_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan"
)

// githubExample is the example file of GitHub's "About code owners", without
// its comment lines and with the last /apps/github variant as a separate test.
const githubExample = `# This is a comment.
*       @global-owner1 @global-owner2
*.js    @js-owner #This is an inline comment.
*.go docs@example.com
*.txt @octo-org/octocats
/build/logs/ @doctocat
docs/* docs@example.com
apps/ @octocat
/docs/ @doctocat
/scripts/ @doctocat @octocat
**/logs @octocat
/apps/ @octocat
/apps/github
`

func wantOwners(t *testing.T, codeowners string, want map[string]string) {
	t.Helper()
	owners := scan.Owners([]byte(codeowners))
	for path, list := range want {
		if got := strings.Join(owners(path), " "); got != list {
			t.Errorf("owners of %s = %q, want %q", path, got, list)
		}
	}
}

func TestOwnersOfTheGitHubExample(t *testing.T) {
	wantOwners(t, githubExample, map[string]string{
		"README.md":                         "@global-owner1 @global-owner2",
		"web/app.js":                        "@js-owner",
		"main.go":                           "docs@example.com",
		"a/b.txt":                           "@octo-org/octocats",
		"build/logs/x/y":                    "@octocat", // "**/logs" comes later
		"docs/getting-started.md":           "@doctocat",
		"sub/apps/x":                        "@octocat",
		"scripts/x/run.sh":                  "@doctocat @octocat",
		"deeply/nested/logs/a":              "@octocat",
		"apps/web/a.js":                     "@octocat",
		"apps/github/x":                     "",
		"docs-other/build-app/trouble.yaml": "@global-owner1 @global-owner2",
	})
}

func TestLaterLineGivesASubdirectoryItsOwnOwner(t *testing.T) {
	wantOwners(t, "/apps/ @octocat\n/apps/github @doctocat\n", map[string]string{"apps/a": "@octocat", "apps/github/a": "@doctocat"})
}

func TestInvalidOwnerLinesAreSkipped(t *testing.T) {
	wantOwners(t, strings.Join([]string{
		"* @base",
		"/a/ @ok nonsense",
		"/b/ @",
		"/c/ @org/team/extra",
		`\#d @x`,
		"   ",
		"/e/ @a_b @org/team_1 first.last+tag@mail.example.co.uk",
	}, "\r\n"), map[string]string{
		"a/x": "@base", "b/x": "@base", "c/x": "@base", "#d": "@base", "e/x": "@a_b @org/team_1 first.last+tag@mail.example.co.uk",
	})
}

func TestOwnerlessLineMayCarryAComment(t *testing.T) {
	wantOwners(t, "* @base\n/free/\t# anyone\n", map[string]string{"free/x": "", "x": "@base"})
}

func TestAByteOrderMarkIsNotPartOfTheFirstOwnerPattern(t *testing.T) {
	wantOwners(t, "\uFEFF* @base\r\n/infra/ @infra\r\n", map[string]string{"x": "@base", "infra/x": "@infra"})
}

func TestSpacesAndCaseInOwnerPatterns(t *testing.T) {
	wantOwners(t, "/my\\ dir/ @space\n/Docs/ @upper\n/a#b @hash\n", map[string]string{
		"my dir/x": "@space", "docs/x": "", "Docs/x": "@upper", "a#b": "@hash",
	})
}

func TestOversizedCodeownersIsNotLoadedLikeOnGitHub(t *testing.T) {
	wantOwners(t, "* @base\n"+strings.Repeat("#", 3<<20), map[string]string{"x": ""})
}

// emit is an extractor that reports one component per file.
func emit(files ...string) model.Extractor {
	return func(*model.Repo) ([]model.Component, []model.Warning) {
		var cs []model.Component
		for _, f := range files {
			cs = append(cs, model.Component{Kind: model.KindRuntime, Name: "node", File: f, Line: 1})
		}
		return cs, []model.Warning{{Code: model.WarnParse, File: files[0], Message: "broken"}}
	}
}

func TestRunStampsSortsAndPassesWarningsOn(t *testing.T) {
	repo := memRepo("api", map[string]string{"CODEOWNERS": "/b/ @b\n"})
	comps, warnings := scan.Run(repo, []model.Extractor{emit("b/x"), emit("a/x", "b/x")})

	var got []string
	for _, c := range comps {
		got = append(got, c.Repo+":"+c.File+" "+strings.Join(c.Owners, ","))
	}
	if want := []string{"api:a/x ", "api:b/x @b"}; !slices.Equal(got, want) {
		t.Errorf("components = %q, want %q", got, want)
	}
	want := []model.Warning{
		{Code: model.WarnParse, Repo: "api", File: "a/x", Message: "broken"},
		{Code: model.WarnParse, Repo: "api", File: "b/x", Message: "broken"},
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %v, want %v", warnings, want)
	}
}

func TestFirstCodeownersLocationWins(t *testing.T) {
	files := map[string]string{"docs/CODEOWNERS": "* @docs", "CODEOWNERS": "* @root", ".github/CODEOWNERS": "* @github"}
	for _, c := range []struct{ remove, want string }{{"", "@github"}, {".github/CODEOWNERS", "@root"}, {"CODEOWNERS", "@docs"}} {
		delete(files, c.remove)
		comps, _ := scan.Run(memRepo("api", files), []model.Extractor{emit("x")})
		if got := strings.Join(comps[0].Owners, " "); got != c.want {
			t.Errorf("without %q the owner is %q, want %q", c.remove, got, c.want)
		}
	}
}

func TestUnreadableCodeownersIsAWarning(t *testing.T) {
	repo := memRepo("api", map[string]string{"CODEOWNERS": ""})
	repo.Read = func(string) ([]byte, error) { return nil, errors.New("disk on fire") }
	comps, warnings := scan.Run(repo, []model.Extractor{emit("x")})
	if len(comps) != 1 || len(warnings) != 2 || warnings[0].File != "CODEOWNERS" || warnings[0].Repo != "api" {
		t.Errorf("components = %v, warnings = %v", comps, warnings)
	}
}

func brokenExtractor(*model.Repo) ([]model.Component, []model.Warning) {
	var files []string
	return []model.Component{{File: files[0]}}, nil
}

func TestPanicInAnExtractorLeavesTheOthersAndIsAWarning(t *testing.T) {
	private := func(*model.Repo) ([]model.Component, []model.Warning) { panic("cannot open /home/me/secret") }
	comps, warnings := scan.Run(memRepo("api", nil), []model.Extractor{brokenExtractor, emit("x"), private})

	if len(comps) != 1 || comps[0].File != "x" || comps[0].Repo != "api" {
		t.Errorf("components = %v", comps)
	}
	var got []model.Warning
	for _, w := range warnings {
		if w.Code == model.WarnInternal {
			got = append(got, w)
		}
	}
	if len(got) != 2 || len(warnings) != 3 {
		t.Fatalf("warnings = %v", warnings)
	}
	for i, want := range []string{"extractor 1 of 3 (scan_test.brokenExtractor)", "extractor 3 of 3 (scan_test."} {
		w := got[i]
		if !w.Incomplete() || w.Repo != "api" || !strings.HasPrefix(w.Message, want) ||
			strings.Contains(w.Message, "/") || strings.Contains(w.Message, "\n") {
			t.Errorf("warning = %+v, want the message to start with %q", w, want)
		}
	}
	if !strings.Contains(got[0].Message, "index out of range") {
		t.Errorf("the message does not say what happened: %s", got[0].Message)
	}
}
