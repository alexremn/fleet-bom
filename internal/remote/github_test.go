// SPDX-License-Identifier: Apache-2.0

package remote_test

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/remote"
)

const token = "s3cret-token"

// gitHub is a fake API server. Handlers are keyed by the escaped path.
type gitHub struct {
	*httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests []*http.Request
	before   func(r *http.Request) func() // runs before a handler, its result after
}

type object = map[string]any

func newGitHub(t *testing.T) *gitHub {
	t.Helper()
	g := &gitHub{handlers: map[string]http.HandlerFunc{}}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.requests = append(g.requests, r)
		handler, before := g.handlers[r.URL.EscapedPath()], g.before
		g.mu.Unlock()
		if before != nil {
			defer before(r)()
		}
		if handler == nil {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *gitHub) on(path string, handler http.HandlerFunc) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.handlers[path] = handler
}

// paths lists the escaped paths requested so far, sorted.
func (g *gitHub) paths() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var paths []string
	for _, r := range g.requests {
		paths = append(paths, r.URL.EscapedPath())
	}
	slices.Sort(paths)
	return paths
}

func (g *gitHub) count(path string) int {
	n := 0
	for _, p := range g.paths() {
		if p == path {
			n++
		}
	}
	return n
}

func reply(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(v) }
}

func status(code int, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"message":"response-body"}`))
	}
}

func info(name, branch string, archived bool) object {
	return object{"full_name": name, "default_branch": branch, "archived": archived}
}

func sha(path string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(path))) }

func blobPath(repo, path string) string { return "/repos/" + repo + "/git/blobs/" + sha(path) }

func treePath(repo, branch string) string {
	return "/repos/" + repo + "/git/trees/" + url.PathEscape("refs/heads/"+branch)
}

func entry(path, mode, kind string, size int) object {
	return object{"path": path, "mode": mode, "type": kind, "sha": sha(path), "size": size}
}

// repo serves a repository whose default branch is main.
func (g *gitHub) repo(name string, files map[string]string) {
	entries := []object{}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		entries = append(entries, entry(path, "100644", "blob", len(files[path])))
	}
	g.on("/repos/"+name, reply(info(name, "main", false)))
	g.tree(name, "main", files, object{"tree": entries, "truncated": false})
}

// tree serves the given tree and the blobs of files.
func (g *gitHub) tree(name, branch string, files map[string]string, tree object) {
	g.on(treePath(name, branch), reply(tree))
	for path, content := range files {
		g.on(blobPath(name, path), func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Accept") != "application/vnd.github.raw+json" {
				reply(object{"encoding": "base64"})(w, r)
				return
			}
			_, _ = w.Write([]byte(content))
		})
	}
}

type result struct {
	repos    map[string]map[string]string
	warnings []model.Warning
	err      error
	log      string
}

// each runs remote.Each against the server and reads every file it gets.
func (g *gitHub) each(ctx context.Context, cfg remote.Config) result {
	if cfg.BaseURL == "" {
		cfg.BaseURL = g.URL
	}
	cfg.Token, cfg.UserAgent = token, "fleet-bom/test"
	var log strings.Builder
	cfg.Log = &log

	var mu sync.Mutex
	res := result{repos: map[string]map[string]string{}}
	res.warnings, res.err = remote.Each(ctx, cfg, func(repo *model.Repo) {
		files := map[string]string{}
		for _, path := range repo.Files {
			content, err := repo.Read(path)
			if err != nil {
				content = []byte("error: " + err.Error())
			}
			files[path] = string(content)
		}
		mu.Lock()
		defer mu.Unlock()
		if _, twice := res.repos[repo.Name]; twice {
			res.err = fmt.Errorf("%s was delivered twice", repo.Name)
			return
		}
		res.repos[repo.Name] = files
	})
	res.log = log.String()
	return res
}

// clean runs each and fails the test on an error or a warning.
func (g *gitHub) clean(t *testing.T, cfg remote.Config) result {
	t.Helper()
	res := g.each(t.Context(), cfg)
	if res.err != nil || len(res.warnings) > 0 {
		t.Fatalf("error %v, warnings %+v", res.err, res.warnings)
	}
	return res
}

func (r result) names() []string { return slices.Sorted(maps.Keys(r.repos)) }

func wantNames(t *testing.T, res result, names ...string) {
	t.Helper()
	if got := res.names(); !slices.Equal(got, names) {
		t.Errorf("repositories = %q, want %q", got, names)
	}
}

func wantFiles(t *testing.T, res result, repo string, files map[string]string) {
	t.Helper()
	if got := res.repos[repo]; !maps.Equal(got, files) {
		t.Errorf("files of %s = %q, want %q", repo, got, files)
	}
}

func wantWarnings(t *testing.T, res result, want ...model.Warning) {
	t.Helper()
	if res.err != nil {
		t.Fatalf("unexpected error: %v", res.err)
	}
	if !slices.Equal(res.warnings, want) {
		t.Errorf("warnings = %+v\nwant %+v", res.warnings, want)
	}
}

func fetchWarning(repo, file, message string) model.Warning {
	return model.Warning{Code: model.WarnFetch, Repo: repo, File: file, Message: message}
}
