// SPDX-License-Identifier: Apache-2.0

// Package remote reads repositories through the GitHub REST API without
// cloning them. It uses net/http only.
//
// It reads the default branch: one request for the file tree, then one for
// each file that the scan needs.
//
// A private repository that the token may not see is missing from the list of
// an organisation, and GitHub does not say so. Config.Org therefore means
// "every repository this token can see"; nothing warns about the others. A
// repository named in Config.Repos always gives a warning when it cannot be
// read.
package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/alexremn/fleet-bom/internal/model"
)

// maxRepos is the number of repositories held in memory at a time.
const maxRepos = 4

// Config selects what to read and how.
type Config struct {
	BaseURL     string       // GITHUB_API_URL; "" means https://api.github.com
	Token       string       // GITHUB_TOKEN; required
	Org         string       // every non-archived repository of this organisation
	Repos       []string     // "owner/name", always included
	ExtraIgnore []byte       // content of --ignore-file
	UserAgent   string       // "fleet-bom/<version>"
	Client      *http.Client // nil means a client with a 30 s timeout
	Log         io.Writer    // lines for stderr that are not part of a report; nil discards them
}

// Names go into URLs unescaped, so nothing that has a meaning there passes.
var (
	ownerSyntax = regexp.MustCompile(`\A[A-Za-z0-9_-]+\z`)
	repoSyntax  = regexp.MustCompile(`\A[A-Za-z0-9_-]+/[A-Za-z0-9._-]+\z`)
)

func validRepo(name string) bool {
	return repoSyntax.MatchString(name) && !strings.HasSuffix(name, "/.") && !strings.HasSuffix(name, "/..")
}

// warnings collects from several goroutines.
type warnings struct {
	mu   sync.Mutex
	list []model.Warning
}

func (w *warnings) add(list ...model.Warning) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.list = append(w.list, list...)
}

func failure(repo, file string, err error) model.Warning {
	return model.Warning{Code: model.WarnFetch, Repo: repo, File: file, Message: err.Error()}
}

// Each calls fn once per repository, from several goroutines, with the files
// already downloaded. Failures that concern one repository are returned as
// warnings; the error is non-nil only when nothing could be listed at all, the
// configuration is unusable or ctx is cancelled.
//
// A file that could not be downloaded stays in Repo.Files and its Read fails,
// as for an unreadable local file.
func Each(ctx context.Context, cfg Config, fn func(*model.Repo)) ([]model.Warning, error) {
	c, err := newClient(cfg)
	if err != nil {
		return nil, err
	}
	var found warnings
	repos, err := c.selected(ctx, cfg, &found)
	if err != nil {
		return nil, err
	}
	parallel(maxRepos, repos, func(r repository) {
		repo, ws := c.read(ctx, r, cfg.ExtraIgnore)
		found.add(ws...)
		if repo != nil {
			fn(repo)
		}
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return model.SortWarnings(found.list), nil
}

// repository is what GitHub says about one.
type repository struct {
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Archived      bool   `json:"archived"`
}

// key compares names the way GitHub does.
func key(name string) string { return strings.ToLower(name) }

// selected returns the repositories to read, each one once.
func (c *client) selected(ctx context.Context, cfg Config, found *warnings) ([]repository, error) {
	var listed []repository
	if cfg.Org != "" {
		var err error
		if listed, err = c.organisation(ctx, cfg.Org, found); err != nil {
			return nil, err
		}
	}
	known := map[string]repository{}
	for _, r := range listed {
		known[key(r.FullName)] = r
	}

	seen := map[string]bool{}
	var repos []repository
	add := func(r repository) {
		if !seen[key(r.FullName)] {
			seen[key(r.FullName)] = true
			repos = append(repos, r)
		}
	}
	for _, r := range c.named(ctx, cfg.Repos, known, found) {
		add(r)
	}
	archived := map[string]bool{}
	for _, r := range listed {
		if r.Archived && !seen[key(r.FullName)] {
			archived[key(r.FullName)] = true
			continue
		}
		add(r)
	}
	switch n := len(archived); n {
	case 0:
	case 1:
		c.logf("skipped 1 archived repository (name it in --repos to include it)")
	default:
		c.logf("skipped %d archived repositories (name them in --repos to include them)", n)
	}
	return repos, ctx.Err()
}

// organisation lists the repositories of an organisation. When a later page
// fails, the ones already listed are returned and the rest is a warning.
func (c *client) organisation(ctx context.Context, org string, found *warnings) ([]repository, error) {
	var listed []repository
	isPartial := false
	next, err := c.url("/orgs/" + org + "/repos?per_page=100&type=all")
	for err == nil && next != nil {
		var page []repository
		var header http.Header
		if header, err = c.getJSON(ctx, next, &page); err != nil {
			break
		}
		for _, r := range page {
			if !validRepo(r.FullName) {
				return nil, fmt.Errorf("cannot list the repositories of organisation %q: %w", org, unexpected(next))
			}
		}
		listed = append(listed, page...)
		if strings.HasPrefix(header.Get("X-GitHub-SSO"), "partial-results") {
			isPartial = true
		}
		next, err = c.nextPage(next, header)
	}
	if isPartial {
		found.add(failure(org, "", errors.New("cannot list every repository of the organisation: "+
			"the token is not authorised for its single sign-on")))
	}
	var failed *requestError
	switch {
	case err == nil || ctx.Err() != nil:
		return listed, ctx.Err()
	case len(listed) > 0:
		found.add(failure(org, "", fmt.Errorf("cannot list every repository of the organisation: %w", err)))
		return listed, nil
	case errors.As(err, &failed) && failed.status == http.StatusNotFound:
		return nil, fmt.Errorf("organisation %q not found or not visible to this token; for a user account pass --repos", org)
	}
	return nil, fmt.Errorf("cannot list the repositories of organisation %q: %w", org, err)
}

// named looks up the repositories that the user named, unless the listing of
// the organisation already describes them.
func (c *client) named(ctx context.Context, names []string, known map[string]repository, found *warnings) []repository {
	repos := make([]repository, len(names))
	asked := map[string]bool{}
	var unknown []int
	for i, name := range names {
		r, ok := known[key(name)]
		if repos[i] = r; !ok && !asked[key(name)] {
			asked[key(name)] = true
			unknown = append(unknown, i)
		}
	}
	parallel(maxRequests, unknown, func(i int) {
		u, err := c.url("/repos/" + names[i])
		if err == nil {
			_, err = c.getJSON(ctx, u, &repos[i])
		}
		if err == nil && !validRepo(repos[i].FullName) {
			err = unexpected(u)
		}
		if err != nil {
			repos[i] = repository{}
			found.add(failure(names[i], "", err))
		}
	})
	var ok []repository
	for _, r := range repos {
		if r.FullName != "" {
			ok = append(ok, r)
		}
	}
	return ok
}

// parallel calls do for every item, at most limit at a time, and returns when
// all calls have returned. A panic in one of them continues in the caller, who
// can recover it; in a goroutine it would end the program.
func parallel[T any](limit int, items []T, do func(T)) {
	var running sync.WaitGroup
	slots := make(chan struct{}, limit)
	panics := make(chan any, 1) // the first one
	for _, item := range items {
		slots <- struct{}{}
		running.Go(func() {
			defer func() {
				if caught := recover(); caught != nil {
					select {
					case panics <- caught:
					default:
					}
				}
				<-slots
			}()
			do(item)
		})
	}
	running.Wait()
	select {
	case caught := <-panics:
		panic(caught)
	default:
	}
}
