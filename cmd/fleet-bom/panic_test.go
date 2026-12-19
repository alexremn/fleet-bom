// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

// breakExtractors makes the first extractor panic until the test ends.
func breakExtractors(t *testing.T) {
	t.Helper()
	original := extractors
	t.Cleanup(func() { extractors = original })
	broken := func(*model.Repo) ([]model.Component, []model.Warning) {
		var none []string
		_ = none[len(none)]
		return nil, nil
	}
	extractors = append([]model.Extractor{broken}, original[1:]...)
}

func TestAnExtractorThatPanicsMakesTheScanIncomplete(t *testing.T) {
	breakExtractors(t)
	clean := repoDir(t, "app", map[string]string{".nvmrc": cleanNvmrc})
	affected := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})

	res := invoke(t, "scan", clean)

	wantCode(t, res, exitError)
	wantText(t, "stderr", res.stderr, "warning: app: extractor 1 of 5 ", "index out of range", "[internal-error]",
		"fleet-bom: scan incomplete: 1 warning")
	wantCode(t, invoke(t, "scan", affected), exitFindings)
}

// onceBroken panics at its first use and then collects what is written.
type onceBroken struct {
	bytes.Buffer
	value any
}

func (w *onceBroken) Write(p []byte) (int, error) {
	if value := w.value; value != nil {
		w.value = nil
		panic(value)
	}
	return w.Buffer.Write(p)
}

func wantInternalError(t *testing.T, code int, stderr string) {
	t.Helper()
	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	if !strings.HasPrefix(stderr, "fleet-bom: internal error") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("stderr = %q, want one line about an internal error", stderr)
	}
	for _, secret := range []string{"/Users/secret", "goroutine", ".go:"} {
		if strings.Contains(stderr, secret) {
			t.Errorf("stderr contains %q: %s", secret, stderr)
		}
	}
}

// Go ends a program that panics with code 2, which means "matches" here.

func TestAPanicInTheMainGoroutineIsAnError(t *testing.T) {
	dir := repoDir(t, "app", map[string]string{".nvmrc": criticalNvmrc})
	stdout := &onceBroken{value: errors.New("cannot use /Users/secret")}
	var stderr bytes.Buffer

	code := run(t.Context(), []string{"scan", dir}, stdout, &stderr, func(string) string { return "" })

	wantInternalError(t, code, stderr.String())
}

func TestAPanicWhileReadingTheSourceIsAnError(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"scan", "--org", "acme"}, &stdout, &stderr, func(string) string { panic("/Users/secret") })

	wantInternalError(t, code, stderr.String())
}

func TestAPanicInARequestToGitHubIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0") // makes the request log to stderr
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	env := map[string]string{"GITHUB_API_URL": server.URL, "GITHUB_TOKEN": testToken}
	var stdout bytes.Buffer
	stderr := &onceBroken{value: "/Users/secret"}

	code := run(t.Context(), []string{"scan", "--repos", "acme/api"}, &stdout, stderr, func(name string) string { return env[name] })

	wantInternalError(t, code, stderr.String())
}

func TestAPanicWhileScanningARepositoryIsAnError(t *testing.T) {
	inv := &inventory{}

	err := inv.addAll(t.Context(), []*model.Repo{nil}) // scan.Run needs a repository

	if err == nil || !strings.Contains(err.Error(), "internal error") {
		t.Errorf("error = %v, want an internal error", err)
	}
}
