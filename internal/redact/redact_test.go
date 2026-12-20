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

func TestUserInfoOfAReferenceIsDroppedBeforeAnyHost(t *testing.T) {
	for text, want := range map[string]string{
		"token@registry/acme/node:26.1.0":           "registry/acme/node:26.1.0",
		"token@registry/node:26@sha256:00ff":        "registry/node:26@sha256:00ff",
		"dG9rZW4=@registry/node":                    "registry/node",
		"docker://token@registry/node":              "docker://registry/node",
		"docker://to/ken+x=@ghcr.io/node:26":        "docker://ghcr.io/node:26",
		"docker://u:to/ken@registry/node@sha256:0f": "docker://registry/node@sha256:0f",
		"oci://to/ken@registry/charts":              "oci://registry/charts",
		"oci://registry/charts?t=a@b/secret":        "oci://registry/charts",
		"oci://to/ken@registry/x?t=a@b/secret":      "oci://registry/x",
		"docker://to/ken@ghcr.io":                   "docker://ghcr.io",
		"docker://u:to/ken@ghcr.io:443":             "docker://ghcr.io:443",
		"'oci://to/ken@ghcr.io'":                    "'oci://ghcr.io'",
		"oci://to/ken@ghcr.io?t=a@b.example/secret": "oci://ghcr.io",
		`"token@registry/node:${var.tag}"`:          `"registry/node:${var.tag}"`,
		`var.x ? "token@registry/a" : "t@other/b"`:  `var.x ? "registry/a" : "other/b"`,
		"tok${X}en@registry/node":                   "registry/node",
		"u:pass@registry/node":                      "registry/node",
		"token@ghcr.io":                             "ghcr.io",
		"u:pass@ghcr.io":                            "ghcr.io",
		"token@ghcr.io:443":                         "ghcr.io:443",
		"to/ken+x=@registry/node:26":                "registry/node:26",
		"to/ken@ghcr.io":                            "ghcr.io",
		"to@ken@registry/node":                      "registry/node",
		"token@$HOST/node:1":                        "$HOST/node:1",
		"token@${var.host}/node:1":                  "${var.host}/node:1",
		"u:pass@${var.host}:5000/node:1":            "${var.host}:5000/node:1",
		"token@[::1]:5000/node":                     "[::1]:5000/node",
		"token@ghcr.io:26.1.0":                      "ghcr.io:26.1.0",
	} {
		if got := redact.Reference(text); got != want {
			t.Errorf("Reference(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestReferenceWithoutCredentialsIsKept(t *testing.T) {
	for _, text := range []string{
		"", "node:26.1.0@sha256:00ff", "node@sha256:0011", "host:5000/acme/node@sha256:00ff", "registry/node:26",
		"node@26.1.0", "node@latest", "node@${DIGEST}", "node@{{ .Values.digest }}", "{{ .Values.user }}@registry/node",
		"${USER}@registry/node", "@acme", "git@github.com:acme/web.git", "redis-17.0.0.tgz",
		"node@1.0.rc1", "node@v1.2.x", "https://host/a@b/c", "acme/node:26@${DIGEST}", "${REGISTRY}/acme/node:26",
		"docker://acme/node@sha256:00ff", "docker://acme/node@${DIGEST}", "oci://registry/charts/web",
		"docker://acme/node@latest", "docker://acme/node@v1.2.x", "docker://acme/node@26.1.0",
	} {
		if got := redact.Reference(text); got != text {
			t.Errorf("Reference(%q) = %q", text, got)
		}
	}
}

func TestUserInfoOfARepositoryIsDroppedAlsoWhenNothingFollowsTheHost(t *testing.T) {
	for text, want := range map[string]string{
		"token@c.example.com":      "c.example.com",
		"token@registry":           "registry",
		"token@registry:5000":      "registry:5000",
		"u:pass@registry":          "registry",
		"token@registry/":          "registry/",
		"token@registry/charts":    "registry/charts",
		"https://u:pass@h/x?t=a":   "https://h/x",
		"https://h/x?token=abc":    "https://h/x",
		"oci://token@registry":     "oci://registry",
		"@acme":                    "@acme",
		"alias:acme":               "alias:acme",
		"https://h.example.com/x/": "https://h.example.com/x/",
		"git@github.com:a/web.git": "git@github.com:a/web.git",
		"":                         "",
	} {
		if got := redact.Repository(text); got != want {
			t.Errorf("Repository(%q) = %q, want %q", text, got, want)
		}
	}
}
