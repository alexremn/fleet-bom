// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/render"
)

const testToken = "s3cret-token"

// fakeGitHub serves acme/api (one finding), acme/web (clean) and the
// organisation acme, which also has an archived repository.
func fakeGitHub(t *testing.T) (baseURL string) {
	t.Helper()
	answers := map[string]string{
		"/orgs/acme/repos": `[{"full_name":"acme/api","default_branch":"main"},{"full_name":"acme/web","default_branch":"main"},` +
			`{"full_name":"acme/old","default_branch":"main","archived":true}]`,
		"/repos/acme/api": `{"full_name":"acme/api","default_branch":"main"}`,
		"/repos/acme/api/git/trees/refs/heads/main": `{"tree":[{"path":".nvmrc","mode":"100644","type":"blob","sha":"a1","size":7}]}`,
		"/repos/acme/api/git/blobs/a1":              criticalNvmrc,
		"/repos/acme/web/git/trees/refs/heads/main": `{"tree":[{"path":".nvmrc","mode":"100644","type":"blob","sha":"b1","size":8}]}`,
		"/repos/acme/web/git/blobs/b1":              cleanNvmrc,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, ok := answers[r.URL.Path]
		if !ok || r.Header.Get("Authorization") != "Bearer "+testToken {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, answer)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestOrganisationIsScannedThroughTheAPI(t *testing.T) {
	env := map[string]string{"GITHUB_API_URL": fakeGitHub(t), "GITHUB_TOKEN": testToken}

	res := invokeWith(t.Context(), t, env, "scan", "--org", "acme")

	wantCode(t, res, exitFindings)
	wantText(t, "stdout", res.stdout, "acme/api:.nvmrc:1", "in 2 repositories")
	wantText(t, "stderr", res.stderr, "skipped 1 archived repository")
}

func TestGhTokenIsTheFallback(t *testing.T) {
	env := map[string]string{"GITHUB_API_URL": fakeGitHub(t), "GH_TOKEN": testToken}

	wantCode(t, invokeWith(t.Context(), t, env, "query", "--repos", "acme/api", "node@26"), exitFindings)
}

func TestARepositoryThatCannotBeReadMakesTheScanIncomplete(t *testing.T) {
	env := map[string]string{"GITHUB_API_URL": fakeGitHub(t), "GITHUB_TOKEN": testToken}

	alone := invokeWith(t.Context(), t, env, "scan", "--repos", "acme/nope")
	withFinding := invokeWith(t.Context(), t, env, "scan", "--repos", "acme/nope,acme/api")

	wantCode(t, alone, exitError)
	wantText(t, "stdout", alone.stdout, "SCAN INCOMPLETE")
	wantText(t, "stderr", alone.stderr, "warning: acme/nope: ", "[fetch-error]")
	wantCode(t, withFinding, exitFindings)
}

func TestAnEmptyOrgIsNotAScanOfTheWorkingDirectory(t *testing.T) {
	t.Chdir(repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc}))
	env := map[string]string{"GITHUB_API_URL": fakeGitHub(t), "GITHUB_TOKEN": testToken}

	wantUsageError(t, invokeWith(t.Context(), t, env, "scan", "--org", ""), "no organisation")
	wantUsageError(t, invokeWith(t.Context(), t, env, "scan", "--repos", ""), "no repository")
}

func TestAnEmptyOrgOrRepositoryListNextToTheOtherIsAnError(t *testing.T) {
	env := map[string]string{"GITHUB_API_URL": fakeGitHub(t), "GITHUB_TOKEN": testToken}

	for _, args := range [][]string{{"scan"}, {"query", "node"}} {
		wantUsageError(t, invokeWith(t.Context(), t, env, append(args, "--org", "", "--repos", "acme/web")...), "--org is empty")
		wantUsageError(t, invokeWith(t.Context(), t, env, append(args, "--org", " ", "--repos", "acme/web")...), "--org is empty")
		wantUsageError(t, invokeWith(t.Context(), t, env, append(args, "--org", "acme", "--repos", "")...), "--repos is empty")
	}
}

func TestTheTokenIsInNoOutput(t *testing.T) {
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		env := map[string]string{"GITHUB_API_URL": fakeGitHub(t), name: testToken}
		for _, format := range render.Formats {
			res := invokeWith(t.Context(), t, env, "scan", "-o", format, "--org", "acme", "--repos", "acme/nope")
			if strings.Contains(res.stdout+res.stderr, testToken) {
				t.Errorf("%s in %s output:\n%s%s", name, format, res.stdout, res.stderr)
			}
		}
	}
}

func TestCancellingARunningScanEndsIt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		cancel() // the request is never answered
		<-released
	}))
	defer server.Close()
	defer close(released)
	env := map[string]string{"GITHUB_API_URL": server.URL, "GITHUB_TOKEN": testToken}

	wantUsageError(t, invokeWith(ctx, t, env, "scan", "--repos", "acme/api"), "interrupted")
}
