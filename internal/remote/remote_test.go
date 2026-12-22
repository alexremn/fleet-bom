// SPDX-License-Identifier: Apache-2.0

package remote_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/remote"
)

func TestEveryPageOfAnOrganisationIsRead(t *testing.T) {
	gh := newGitHub(t)
	for _, name := range []string{"acme/a", "acme/b", "acme/c"} {
		gh.repo(name, map[string]string{".nvmrc": name})
	}
	gh.on("/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("per_page") != "100" || q.Get("type") != "all" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s/organizations/7/repos?page=3>; rel="last", <%[1]s/organizations/7/repos?page=2>; rel="next"`, gh.URL))
		reply([]object{info("acme/a", "main", false)})(w, r)
	})
	gh.on("/organizations/7/repos", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "3" {
			w.Header().Set("Link", fmt.Sprintf(`<%s/organizations/7/repos?page=2>; rel="prev"`, gh.URL))
			reply([]object{info("acme/c", "main", false)})(w, r)
			return
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s/orgs/acme/repos>; rel="prev", <%[1]s/organizations/7/repos?page=3>; rel="next"`, gh.URL))
		reply([]object{info("acme/b", "main", false)})(w, r)
	})

	res := gh.clean(t, remote.Config{Org: "acme"})

	wantNames(t, res, "acme/a", "acme/b", "acme/c")
	wantFiles(t, res, "acme/b", map[string]string{".nvmrc": "acme/b"})
}

func TestFailedLaterPageIsAWarningAndListedRepositoriesAreRead(t *testing.T) {
	foreign := newGitHub(t)
	for name, next := range map[string]string{
		"GET /page2: HTTP 404 Not Found (it does not exist or this token cannot see it)": "/page2?page=2",
		"GET /orgs/acme/repos: the next page is on another host":                         foreign.URL + "/page2?page=2",
	} {
		gh := newGitHub(t)
		gh.repo("acme/a", nil)
		gh.on("/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Link", "<"+next+`>; rel="next"`)
			reply([]object{info("acme/a", "main", false)})(w, r)
		})

		res := gh.each(t.Context(), remote.Config{Org: "acme"})

		wantNames(t, res, "acme/a")
		wantWarnings(t, res, fetchWarning("acme", "", "cannot list every repository of the organisation: "+name))
	}
	if got := foreign.paths(); len(got) > 0 {
		t.Errorf("the other host was asked for %q", got)
	}
}

func TestAListingThatSingleSignOnCutsShortIsAWarning(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/a", nil)
	gh.on("/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-GitHub-SSO", "partial-results; organizations=21955855")
		reply([]object{info("acme/a", "main", false)})(w, r)
	})

	res := gh.each(t.Context(), remote.Config{Org: "acme"})

	wantNames(t, res, "acme/a")
	wantWarnings(t, res, fetchWarning("acme", "",
		"cannot list every repository of the organisation: the token is not authorised for its single sign-on"))
}

func TestArchivedRepositoriesAreSkippedUnlessNamed(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/live", nil)
	gh.repo("acme/named", nil)
	gh.on("/orgs/acme/repos", reply([]object{
		info("acme/live", "main", false), info("acme/named", "main", true),
		info("acme/old", "main", true), info("acme/older", "main", true),
	}))
	gh.on("/repos/acme/named", reply(info("acme/named", "main", true)))

	res := gh.clean(t, remote.Config{Org: "acme", Repos: []string{"acme/named"}})

	wantNames(t, res, "acme/live", "acme/named")
	if want := "skipped 2 archived repositories (name them in --repos to include them)\n"; res.log != want {
		t.Errorf("log = %q, want %q", res.log, want)
	}
	if res = gh.clean(t, remote.Config{Repos: []string{"acme/named"}}); res.log != "" {
		t.Errorf("log = %q, want none without --org", res.log)
	}
	wantNames(t, res, "acme/named")
}

func TestRepositoryNamedTwiceIsReadOnce(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	gh.repo("acme/new", nil)
	gh.on("/orgs/acme/repos", reply([]object{info("acme/api", "main", false), info("acme/new", "main", false)}))
	// A renamed repository answers under its new name.
	gh.on("/repos/acme/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/repositories/5", http.StatusMovedPermanently)
	})
	gh.on("/repositories/5", reply(info("acme/new", "main", false)))

	res := gh.clean(t, remote.Config{Org: "acme", Repos: []string{"acme/api", "ACME/Api", "acme/old"}})

	wantNames(t, res, "acme/api", "acme/new")
	for _, name := range []string{"acme/api", "acme/new"} {
		if n := gh.count(treePath(name, "main")); n != 1 {
			t.Errorf("the tree of %s was requested %d times", name, n)
		}
	}
}

func TestDefaultBranchIsReadAndItsNameIsEscaped(t *testing.T) {
	gh := newGitHub(t)
	const branch = "release/1.x#50%?"
	files := map[string]string{".nvmrc": "26"}
	gh.on("/repos/acme/api", reply(info("acme/api", branch, false)))
	gh.tree("acme/api", branch, files, object{"tree": []object{entry(".nvmrc", "100644", "blob", 2)}})

	res := gh.clean(t, remote.Config{Repos: []string{"acme/api"}})

	wantFiles(t, res, "acme/api", files)
	if path := "/repos/acme/api/git/trees/refs%2Fheads%2Frelease%2F1.x%2350%25%3F"; gh.count(path) != 1 {
		t.Errorf("requests = %q, want %s", gh.paths(), path)
	}
}

func TestBaseURLMayHaveAPath(t *testing.T) {
	gh := newGitHub(t)
	gh.on("/api/v3/repos/acme/api", reply(info("acme/api", "main", false)))
	gh.on("/api/v3/repos/acme/api/git/trees/refs%2Fheads%2Fmain", reply(object{"tree": []object{}}))

	wantNames(t, gh.clean(t, remote.Config{BaseURL: gh.URL + "/api/v3/", Repos: []string{"acme/api"}}), "acme/api")
}

func TestTruncatedTreeIsReadAndWarns(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	files := map[string]string{".nvmrc": "26"}
	gh.tree("acme/api", "main", files, object{"truncated": true, "tree": []object{entry(".nvmrc", "100644", "blob", 2)}})

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}})

	wantFiles(t, res, "acme/api", files)
	wantWarnings(t, res, model.Warning{
		Code: model.WarnTruncated, Repo: "acme/api",
		Message: "GitHub returned only a part of the file tree; the other files were not scanned",
	})
}

func TestSkippedSubmoduleIsNoted(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	files := map[string]string{"a.yaml": "a: 1", "run.yaml": "b: 1"}
	gh.tree("acme/api", "main", files, object{"tree": []object{
		entry("a.yaml", "100644", "blob", 4), entry("run.yaml", "100755", "blob", 4),
		entry("services/web", "160000", "commit", 0), entry("dir.yaml", "040000", "tree", 0),
		entry("vendor/lib", "160000", "commit", 0), entry("old", "160000", "commit", 0),
	}})

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}, ExtraIgnore: []byte("/old/\nDockerfile\n")})

	wantFiles(t, res, "acme/api", files)
	wantWarnings(t, res, model.Warning{Code: model.NoteNested, Repo: "acme/api", File: "services/web",
		Message: "submodule not read; scan its repository as well"})
}

func TestSymlinkThatCouldHideAFileIsNoted(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	files := map[string]string{".fleet-bom-ignore": "/old/\n"}
	gh.tree("acme/api", "main", files, object{"tree": []object{
		entry(".fleet-bom-ignore", "100644", "blob", 6),
		entry("CODEOWNERS", "120000", "blob", 4), entry("link.yaml", "120000", "blob", 4),
		entry("README.md", "120000", "blob", 4), entry("vendor/a.yaml", "120000", "blob", 4),
		entry("old/a.yaml", "120000", "blob", 4), entry("dev/a.yaml", "120000", "blob", 4),
	}})

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}, ExtraIgnore: []byte("dev/\n")})

	wantFiles(t, res, "acme/api", files)
	note := model.Warning{Code: model.NoteSymlink, Repo: "acme/api", Message: "symbolic link not followed"}
	owners, link := note, note
	owners.File, link.File = "CODEOWNERS", "link.yaml"
	wantWarnings(t, res, owners, link)
}

func TestRepositoryAboveTheTotalIsReadInPathOrderUpToIt(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	files := map[string]string{"docs/CODEOWNERS": "* @acme/sre"} // needed for every finding, so it comes first
	want := map[string]string{"docs/CODEOWNERS": "* @acme/sre", "a/big.yaml": "error: " + model.ErrTooLarge.Error()}
	entries := []object{
		entry("z.yaml", "100644", "blob", 1), entry("docs/CODEOWNERS", "100644", "blob", 11),
		entry("a/big.yaml", "100644", "blob", 300<<20), // not downloaded, so it does not count
	}
	for i := range 27 { // 25 files of 10 MiB fit into 256 MiB
		path := fmt.Sprintf("b/%02d.yaml", i)
		files[path] = path
		entries = append(entries, entry(path, "100644", "blob", model.MaxFileSize))
		if i < 25 {
			want[path] = path
		}
	}
	gh.tree("acme/api", "main", files, object{"tree": entries})

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}})

	wantFiles(t, res, "acme/api", want)
	wantWarnings(t, res,
		model.Warning{Code: model.WarnTooLarge, Repo: "acme/api", File: "a/big.yaml", Message: model.ErrTooLarge.Error()},
		model.Warning{
			Code: model.WarnTruncated, Repo: "acme/api", File: "b/25.yaml",
			Message: "the files to scan add up to more than 256 MiB; this file and all later ones in path order were not scanned (3 files)",
		})
	for _, path := range []string{"b/25.yaml", "b/26.yaml", "z.yaml"} {
		if gh.count(blobPath("acme/api", path)) > 0 {
			t.Errorf("%s was requested", path)
		}
	}
}

func TestIgnoredFilesAreNeverRequested(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", map[string]string{
		".fleet-bom-ignore": "/old/\n", "old/a.yaml": "", "dev/b.yaml": "", "c.yaml": "c: 1", "README.md": "",
	})

	res := gh.clean(t, remote.Config{Repos: []string{"acme/api"}, ExtraIgnore: []byte("dev/\n")})

	wantFiles(t, res, "acme/api", map[string]string{".fleet-bom-ignore": "/old/\n", "c.yaml": "c: 1"})
	want := []string{
		"/repos/acme/api", treePath("acme/api", "main"),
		blobPath("acme/api", ".fleet-bom-ignore"), blobPath("acme/api", "c.yaml"),
	}
	slices.Sort(want)
	if got := gh.paths(); !slices.Equal(got, want) {
		t.Errorf("requests = %q, want %q", got, want)
	}
}

func TestBlobAboveTheLimitIsNotRequested(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	gh.tree("acme/api", "main", map[string]string{"big.yaml": "", "max.yaml": "a: 1"}, object{"tree": []object{
		entry("big.yaml", "100644", "blob", model.MaxFileSize+1), entry("max.yaml", "100644", "blob", model.MaxFileSize),
	}})

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}})

	// The extractors report the same warning for a local file.
	warning := model.ReadWarning("big.yaml", model.ErrTooLarge)
	warning.Repo = "acme/api"
	wantWarnings(t, res, warning)
	wantFiles(t, res, "acme/api", map[string]string{"big.yaml": "error: " + model.ErrTooLarge.Error(), "max.yaml": "a: 1"})
	if gh.count(blobPath("acme/api", "big.yaml")) > 0 {
		t.Error("the large blob was requested")
	}
}

func TestEmptyRepositoryIsSkipped(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/empty", nil)
	gh.on(treePath("acme/empty", "main"), status(http.StatusConflict))

	wantNames(t, gh.clean(t, remote.Config{Repos: []string{"acme/empty"}}))
	if gh.count(treePath("acme/empty", "main")) != 1 {
		t.Errorf("requests = %q", gh.paths())
	}
}

func TestPathsMayHoldAnyByte(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", map[string]string{"a\nb \"c\" %2F?#.yaml": "a: 1", "../up.yaml": "b: 1"})

	res := gh.clean(t, remote.Config{Repos: []string{"acme/api"}})

	wantFiles(t, res, "acme/api", map[string]string{"a\nb \"c\" %2F?#.yaml": "a: 1", "../up.yaml": "b: 1"})
}

func TestTwoPathsThatJSONCannotTellApartWarn(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	gh.on(treePath("acme/api", "main"), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tree":[{"path":"` + "\xff" + `.yaml","mode":"100644","type":"blob","sha":"` + sha("x") + `"},` +
			`{"path":"` + "\xfe" + `.yaml","mode":"100644","type":"blob","sha":"` + sha("x") + `"}]}`))
	})
	gh.on(blobPath("acme/api", "x"), reply("x"))

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}})

	wantWarnings(t, res, fetchWarning("acme/api", "\uFFFD.yaml", "several files have this path in the answer of GitHub; only one was read"))
}

func TestMissingRepositoryWarnsAndTheOthersAreRead(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/gone", "acme/api"}})

	wantNames(t, res, "acme/api")
	wantWarnings(t, res, fetchWarning("acme/gone", "", "GET /repos/acme/gone: HTTP 404 Not Found (it does not exist or this token cannot see it)"))
}

func TestFailedBlobWarnsAndTheOtherFilesAreRead(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", map[string]string{"CODEOWNERS": "* @acme/sre", "a.yaml": "a: 1"})
	gh.on(blobPath("acme/api", "CODEOWNERS"), status(http.StatusForbidden))

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}})

	// The file stays listed: without it another CODEOWNERS file would count.
	wantFiles(t, res, "acme/api", map[string]string{"CODEOWNERS": "error: download failed", "a.yaml": "a: 1"})
	wantWarnings(t, res, fetchWarning("acme/api", "CODEOWNERS", "GET "+blobPath("acme/api", "CODEOWNERS")+": HTTP 403 Forbidden"))
}

func TestAnswerThatIsNotWhatWasAskedForIsNotAnEmptyRepository(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	gh.repo("acme/web", nil)
	gh.on(treePath("acme/api", "main"), reply(object{}))
	gh.on("/repos/acme/web", reply(object{}))

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api", "acme/web"}})

	wantNames(t, res)
	wantWarnings(t, res,
		fetchWarning("acme/api", "", "GET /repos/acme/api/git/trees/refs%2Fheads%2Fmain: unexpected answer"),
		fetchWarning("acme/web", "", "GET /repos/acme/web: unexpected answer"))
}

func TestOrganisationThatCannotBeListedIsAnError(t *testing.T) {
	remote.FakeWaits(t)
	gh := newGitHub(t)
	gh.on("/orgs/broken/repos", status(http.StatusBadGateway))
	for org, want := range map[string]string{
		"nobody": `organisation "nobody" not found or not visible to this token; for a user account pass --repos`,
		"broken": `cannot list the repositories of organisation "broken": GET /orgs/broken/repos: HTTP 502 Bad Gateway`,
	} {
		if res := gh.each(t.Context(), remote.Config{Org: org}); res.err == nil || res.err.Error() != want {
			t.Errorf("error = %v, want %s", res.err, want)
		}
	}
}

func TestUnusableConfigurationIsAnErrorBeforeAnyRequest(t *testing.T) {
	gh := newGitHub(t)
	one := []string{"acme/api"}
	for name, cfg := range map[string]remote.Config{
		"no token":            {Token: "", Repos: one},
		"nothing to read":     {Token: token},
		"http":                {Token: token, Repos: one, BaseURL: "http://github.example.com"},
		"http look-alike":     {Token: token, Repos: one, BaseURL: "http://localhost.example.com"},
		"other scheme":        {Token: token, Repos: one, BaseURL: "ftp://localhost"},
		"no host":             {Token: token, Repos: one, BaseURL: "https:///api/v3"},
		"query in base":       {Token: token, Repos: one, BaseURL: gh.URL + "?a=b"},
		"credentials in base": {Token: token, Repos: one, BaseURL: "https://user:hunter2@github.example.com"},
		"bad organisation":    {Token: token, Org: "acme/../x"},
	} {
		if cfg.BaseURL == "" {
			cfg.BaseURL = gh.URL
		}
		_, err := remote.Each(t.Context(), cfg, func(*model.Repo) { t.Errorf("%s: a repository was read", name) })
		if err == nil {
			t.Errorf("%s: no error", name)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the error shows the password", name)
		}
	}
	for _, name := range []string{
		"", "api", "/api", "acme/", "acme/api/x", "acme/..", "acme/.", " acme/api", "acme/api?x", "acme/a%2Fb", "ac me/api", "acme/api\n", "a.b/api",
	} {
		_, err := remote.Each(t.Context(), remote.Config{BaseURL: gh.URL, Token: token, Repos: []string{"acme/api", name}}, func(*model.Repo) {})
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q", name)) {
			t.Errorf("repository %q: error = %v", name, err)
		}
	}
	if got := gh.paths(); len(got) > 0 {
		t.Errorf("requests = %q", got)
	}
}

func TestLoopbackMayUseHTTP(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	base := strings.Replace(gh.URL, "127.0.0.1", "localhost", 1)

	wantNames(t, gh.clean(t, remote.Config{BaseURL: base, Repos: []string{"acme/api"}}), "acme/api")
}

func TestAPanicOfTheCallbackReachesTheCaller(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/a", map[string]string{".nvmrc": "26"})
	gh.repo("acme/b", map[string]string{".nvmrc": "26"})
	defer func() {
		if caught := recover(); caught != "broken" {
			t.Errorf("recovered %v, want the value of the callback", caught)
		}
	}()

	_, err := remote.Each(t.Context(), remote.Config{BaseURL: gh.URL, Token: token, Repos: []string{"acme/a", "acme/b"}},
		func(*model.Repo) { panic("broken") })

	t.Errorf("Each returned (%v) instead of panicking", err)
}
