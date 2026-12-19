// SPDX-License-Identifier: Apache-2.0

package remote_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/remote"
)

const exhausted = "GitHub API rate limit exhausted"

// failing answers the first n requests with first and the others with then.
func failing(n int32, first, then http.HandlerFunc) http.HandlerFunc {
	var seen atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		if seen.Add(1) <= n {
			first(w, r)
			return
		}
		then(w, r)
	}
}

func hangUp(w http.ResponseWriter, _ *http.Request) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		_ = conn.Close()
	}
}

func cutShort(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "100")
	_, _ = w.Write([]byte(`{"full_name"`))
}

func TestRequestsCarryTheDocumentedHeaders(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", map[string]string{".nvmrc": "26"})

	gh.clean(t, remote.Config{Repos: []string{"acme/api"}})

	if len(gh.requests) != 3 {
		t.Fatalf("requests = %q", gh.paths())
	}
	for _, r := range gh.requests {
		accept := "application/vnd.github+json"
		if strings.Contains(r.URL.Path, "/blobs/") {
			accept = "application/vnd.github.raw+json"
		}
		for header, want := range map[string]string{
			"Accept": accept, "X-GitHub-Api-Version": "2022-11-28",
			"User-Agent": "fleet-bom/test", "Authorization": "Bearer " + token,
		} {
			if got := r.Header.Get(header); got != want {
				t.Errorf("%s: %s = %q, want %q", r.URL.Path, header, got, want)
			}
		}
	}
}

func TestTransientFailureIsRetried(t *testing.T) {
	for name, failure := range map[string]http.HandlerFunc{
		"server error": status(http.StatusBadGateway), "closed connection": hangUp, "short body": cutShort,
	} {
		t.Run(name, func(t *testing.T) {
			waits := remote.FakeWaits(t)
			gh := newGitHub(t)
			gh.repo("acme/api", nil)
			gh.on("/repos/acme/api", failing(2, failure, reply(info("acme/api", "main", false))))

			wantNames(t, gh.clean(t, remote.Config{Repos: []string{"acme/api"}}), "acme/api")
			if name != "server error" {
				return // net/http may repeat a request on its own after a lost connection
			}
			if got := waits(); !slices.Equal(got, []time.Duration{time.Second, 2 * time.Second}) {
				t.Errorf("waits = %v", got)
			}
		})
	}
}

func TestLastingFailureIsReportedAfterThreeAttempts(t *testing.T) {
	waits := remote.FakeWaits(t)
	gh := newGitHub(t)
	gh.repo("acme/api", nil)
	gh.on("/repos/acme/down", status(http.StatusServiceUnavailable))
	gh.on("/repos/acme/lost", hangUp)

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/down", "acme/api", "acme/lost"}})

	wantNames(t, res, "acme/api")
	wantWarnings(t, res,
		fetchWarning("acme/down", "", "GET /repos/acme/down: HTTP 503 Service Unavailable"),
		fetchWarning("acme/lost", "", "GET /repos/acme/lost: network error"))
	if n := gh.count("/repos/acme/down"); n != 3 {
		t.Errorf("%d attempts, want 3", n)
	}
	if n := len(waits()); n != 4 {
		t.Errorf("%d waits, want 4", n)
	}
}

func TestUnreachableServerIsReportedWithoutItsAddress(t *testing.T) {
	remote.FakeWaits(t)
	gh := newGitHub(t)
	gh.Close()

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api"}})

	wantWarnings(t, res, fetchWarning("acme/api", "", "GET /repos/acme/api: connection refused"))
}

func TestSecondaryRateLimitIsWaitedOut(t *testing.T) {
	message := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"You have exceeded a secondary rate limit."}`))
	}
	for name, test := range map[string]struct {
		limit http.HandlerFunc
		wait  time.Duration
	}{
		"403 with Retry-After":    {status(http.StatusForbidden, "Retry-After", "7"), 7 * time.Second},
		"429 with Retry-After":    {status(http.StatusTooManyRequests, "Retry-After", "60"), time.Minute},
		"429 without Retry-After": {status(http.StatusTooManyRequests), time.Minute},
		"403 that only says so":   {message, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			waits := remote.FakeWaits(t)
			gh := newGitHub(t)
			gh.repo("acme/api", nil)
			gh.on("/repos/acme/api", failing(3, test.limit, reply(info("acme/api", "main", false))))

			wantNames(t, gh.clean(t, remote.Config{Repos: []string{"acme/api"}}), "acme/api")
			if got := waits(); !slices.Equal(got, []time.Duration{test.wait, test.wait, test.wait}) {
				t.Errorf("waits = %v", got)
			}
		})
	}
}

func TestExhaustedRateLimitStopsRequestsAndWarns(t *testing.T) {
	for name, test := range map[string]struct {
		limit    http.HandlerFunc
		requests int
		log      string
	}{
		"nothing remains": {
			status(http.StatusForbidden, "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", "1800000000"),
			1, "; it resets at 2027-01-15T08:00:00Z",
		},
		"a long Retry-After":        {status(http.StatusForbidden, "Retry-After", "61"), 1, "; it resets at "},
		"an absurd Retry-After":     {status(http.StatusForbidden, "Retry-After", "9999999999999"), 1, "; it resets at "},
		"still limited after waits": {status(http.StatusTooManyRequests, "Retry-After", "1"), 4, "; it resets at "},
	} {
		t.Run(name, func(t *testing.T) {
			remote.FakeWaits(t)
			gh := newGitHub(t)
			gh.on("/orgs/acme/repos", reply([]object{info("acme/a", "main", false)}))
			gh.repo("acme/a", map[string]string{"a.yaml": "", "b.yaml": "", ".fleet-bom-ignore": ""})
			gh.on(blobPath("acme/a", ".fleet-bom-ignore"), test.limit)

			res := gh.each(t.Context(), remote.Config{Org: "acme"})

			wantNames(t, res)
			wantWarnings(t, res, fetchWarning("acme/a", "", exhausted))
			if n := len(gh.paths()); n != 2+test.requests {
				t.Errorf("requests = %q", gh.paths())
			}
			if !strings.HasPrefix(res.log, exhausted+test.log) || strings.Count(res.log, "\n") != 1 {
				t.Errorf("log = %q", res.log)
			}
		})
	}
}

func TestEveryUnfinishedRepositoryIsNamedWhenTheRateLimitIsExhausted(t *testing.T) {
	waits := remote.FakeWaits(t)
	gh := newGitHub(t)
	var repos []object
	var want []model.Warning
	for i := range 20 {
		name := fmt.Sprintf("acme/r%02d", i)
		repos = append(repos, info(name, "main", false))
		want = append(want, fetchWarning(name, "", exhausted))
		gh.on(treePath(name, "main"), status(http.StatusForbidden, "X-RateLimit-Remaining", "0"))
	}
	gh.on("/orgs/acme/repos", reply(repos))

	res := gh.each(t.Context(), remote.Config{Org: "acme"})

	wantWarnings(t, res, want...)
	if n := len(gh.paths()); n > 1+4 {
		t.Errorf("%d requests after the limit was reached", n)
	}
	if got := waits(); len(got) > 0 {
		t.Errorf("waits = %v, but the limit ends much later", got)
	}
}

func TestTheLastAllowedRequestStillCounts(t *testing.T) {
	gh := newGitHub(t)
	gh.repo("acme/api", map[string]string{".nvmrc": "26"})
	gh.on(blobPath("acme/api", ".nvmrc"), func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		_, _ = w.Write([]byte("26"))
	})

	res := gh.clean(t, remote.Config{Repos: []string{"acme/api"}})

	wantFiles(t, res, "acme/api", map[string]string{".nvmrc": "26"})
	if res.log != "" {
		t.Errorf("log = %q, but nothing was lost", res.log)
	}
}

func TestRedirectToAnotherHostIsRefused(t *testing.T) {
	other := newGitHub(t)
	gh := newGitHub(t)
	gh.on("/repos/acme/api", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/repos/acme/api", http.StatusFound)
	})
	gh.on("/repos/acme/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/repos/acme/loop", http.StatusFound)
	})

	res := gh.each(t.Context(), remote.Config{Repos: []string{"acme/api", "acme/loop"}})

	wantWarnings(t, res,
		fetchWarning("acme/api", "", "GET /repos/acme/api: refused a redirect to another host"),
		fetchWarning("acme/loop", "", "GET /repos/acme/loop: too many redirects"))
	if got := other.paths(); len(got) > 0 {
		t.Errorf("the other host was asked for %q", got)
	}
}

func TestRedirectToPlainHTTPIsRefused(t *testing.T) {
	gh := newGitHub(t)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/repos/acme/new", http.StatusMovedPermanently)
	}))
	defer secure.Close()

	res := gh.each(t.Context(), remote.Config{BaseURL: secure.URL, Client: secure.Client(), Repos: []string{"acme/api"}})

	wantWarnings(t, res, fetchWarning("acme/api", "", "GET /repos/acme/api: refused a redirect to another host"))
}

func TestFailuresShowNoTokenQueryOrBody(t *testing.T) {
	remote.FakeWaits(t)
	gh := newGitHub(t)
	gh.repo("acme/ok", map[string]string{"a.yaml": "", "b.yaml": ""})
	echo := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte("response-body " + r.Header.Get("Authorization")))
		}
	}
	gh.on("/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", `</page2?after=query-string>; rel="next"`)
		reply([]object{info("acme/ok", "main", false), info("acme/text", "main", false), info("acme/down", "main", false), info("acme/lost", "main", false)})(w, r)
	})
	gh.on("/page2", echo(http.StatusUnauthorized))
	gh.on(blobPath("acme/ok", "a.yaml"), echo(http.StatusForbidden))
	gh.on(blobPath("acme/ok", "b.yaml"), func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://[bad?query-string&"+token)
		w.WriteHeader(http.StatusFound)
	})
	gh.on(treePath("acme/text", "main"), echo(http.StatusOK))
	gh.on(treePath("acme/down", "main"), echo(http.StatusInternalServerError))
	gh.on(treePath("acme/lost", "main"), hangUp)

	res := gh.each(t.Context(), remote.Config{Org: "acme"})

	if res.err != nil || len(res.warnings) != 6 {
		t.Fatalf("error %v, warnings %+v, want 6", res.err, res.warnings)
	}
	shown := fmt.Sprintf("%+v %s", res.warnings, res.log)
	for _, secret := range []string{token, "Bearer", "response-body", "query-string", "?", "127.0.0.1"} {
		if strings.Contains(shown, secret) {
			t.Errorf("%q is shown in %s", secret, shown)
		}
	}
}

func TestRequestsAreLimited(t *testing.T) {
	for name, test := range map[string]struct {
		slow  string // the requests to count
		limit int
	}{
		"eight requests in flight":   {"/blobs/", 8},
		"four repositories together": {"/trees/", 4},
	} {
		t.Run(name, func(t *testing.T) {
			gh := newGitHub(t)
			var cfg remote.Config
			for i := range 6 {
				repo, files := fmt.Sprintf("acme/r%d", i), map[string]string{}
				for j := range 10 {
					files[fmt.Sprintf("%d.yaml", j)] = ""
				}
				gh.repo(repo, files)
				cfg.Repos = append(cfg.Repos, repo)
			}
			var mu sync.Mutex
			var once sync.Once
			flying, most := 0, 0
			full := make(chan struct{})
			gh.before = func(r *http.Request) func() {
				if !strings.Contains(r.URL.Path, test.slow) {
					return func() {}
				}
				mu.Lock()
				flying++
				if most = max(most, flying); flying == test.limit {
					// Time for one more to arrive, which would be one too many.
					once.Do(func() { time.AfterFunc(50*time.Millisecond, func() { close(full) }) })
				}
				mu.Unlock()
				select {
				case <-full:
				case <-time.After(5 * time.Second):
				}
				return func() {
					mu.Lock()
					defer mu.Unlock()
					flying--
				}
			}

			gh.clean(t, cfg)

			if most != test.limit {
				t.Errorf("%d at once, want %d", most, test.limit)
			}
		})
	}
}

func TestCancellationStopsAtOnceAndLeavesNothingBehind(t *testing.T) {
	for name, handler := range map[string]func(cancel func()) http.HandlerFunc{
		"during a wait": func(cancel func()) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				status(http.StatusTooManyRequests, "Retry-After", "60")(w, r)
				time.AfterFunc(20*time.Millisecond, cancel)
			}
		},
		"during a request": func(cancel func()) http.HandlerFunc {
			return func(_ http.ResponseWriter, r *http.Request) {
				cancel()
				<-r.Context().Done()
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := runtime.NumGoroutine()
			gh := newGitHub(t)
			var cfg remote.Config
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			for i := range 30 {
				repo := fmt.Sprintf("acme/r%d", i)
				cfg.Repos = append(cfg.Repos, repo)
				gh.repo(repo, nil)
				gh.on(treePath(repo, "main"), handler(cancel))
			}
			cfg.Client = &http.Client{Transport: &http.Transport{}}

			start := time.Now()
			res := gh.each(ctx, cfg)

			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("took %s", took)
			}
			if !errors.Is(res.err, context.Canceled) || len(res.repos) > 0 {
				t.Errorf("error = %v, repositories = %q", res.err, res.names())
			}
			cfg.Client.CloseIdleConnections()
			gh.Close()
			for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%d goroutines, %d before", runtime.NumGoroutine(), before)
				}
			}
		})
	}
}
