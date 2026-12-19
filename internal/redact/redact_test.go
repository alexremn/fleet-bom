// SPDX-License-Identifier: Apache-2.0

package redact_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/redact"
)

func TestUserInfoAndQueryOfAURLAreDropped(t *testing.T) {
	for text, want := range map[string]string{
		"https://u:pass@charts.example.com/x":                "https://charts.example.com/x",
		"https://token@host/x":                               "https://host/x",
		"https://host/x?token=abc":                           "https://host/x",
		"https://host/x#access_token=abc":                    "https://host/x",
		"https://u:p@ss@host/x":                              "https://host/x",
		"https://u:p/a?s#s@host:8443/x?y":                    "https://host:8443/x",
		"https://u:123@host":                                 "https://host",
		"https://u:pass":                                     "https://", // cut before the "@"
		"git::https://u:pass@host/r.git//m?ref=v1":           "git::https://host/r.git//m",
		`chart = "https://u:pass@host/x?token=abc" # note`:   `chart = "https://host/x" # note`,
		"{url: 'https://u:pass@host/x?t=a'}":                 "{url: 'https://host/x'}",
		"docker://u:pass@host/node:26.1.0":                   "docker://host/node:26.1.0",
		"u:pass@host/node:26.1.0":                            "host/node:26.1.0",
		"u:pa/ss@host:5000/node:26@sha256:00ff":              "host:5000/node:26@sha256:00ff",
		"FROM u:pass@host/node":                              "FROM host/node",
		"FROM ghp_token@ghcr.io/acme/node:26.1.0":            "FROM ghcr.io/acme/node:26.1.0",
		"ghp_token@host:5000/x":                              "host:5000/x",
		"repo: 'ghp_token@charts.example.com/x'":             "repo: 'charts.example.com/x'",
		"ghp_token@localhost/x":                              "localhost/x",
		"ghp_token@10.0.0.5/x":                               "10.0.0.5/x",
		"redis?token=abc":                                    "redis",
		"host/x?token=abc":                                   "host/x",
		"https://u:pass@a/x https://v:word@b/y?z https://c/": "https://a/x https://b/y https://c/",
	} {
		if got := redact.URLs(text); got != want {
			t.Errorf("URLs(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestTextWithoutCredentialsIsKept(t *testing.T) {
	for _, text := range []string{
		"", "26.1.0", "node:26.1.0@sha256:00ff", "docker://node:26-alpine@sha256:00ff", "docker://node:26-alpine",
		"host:5000/acme/node@sha256:00ff", "actions/checkout@v4", "https://host:8443/a@b/c", "https://host:${PORT}/x",
		"https://host:{{ .port }}/x", "git@github.com:acme/web.git", "oci://host/charts/web:1.2.3", "what? a=b",
		"@acme/platform", "me@example.com", "${X:-y}@sha256:00ff", "${X:?a=b}",
		"node@26.1.0/bin", "actions/cache/save@v4.2/x", "@acme/ui@1.2.3/dist", "python@3.12/site", "npm:node@26.1.0",
	} {
		if got := redact.URLs(text); got != text {
			t.Errorf("URLs(%q) = %q", text, got)
		}
	}
}
