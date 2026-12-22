// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

// A pull request can add a template that refers to any key of a values file
// that only exists on the machine of the scan, and the report is public to it.
func TestSecretOfAValuesFileIsNeverShown(t *testing.T) {
	secrets := []string{"CANARY", "canary", "26-CANARY", "26.1.0-c4n4rycanary", "1.2.3+CANARY", "a/canary", "canary:CANARY", "CANARY=true", "u:canary@h", "canary\nkind: canary", "v1CANARY", "ghcr.io/canary/canary:canary", "ghcr.io/canary/node:CANARY", "https://u:canary@h/x.git", "https://canary:canary@github.com/acme/app", "canary$CANARY", "CanaryC4n4ry"}
	for _, template := range []string{
		"image: node:%s", "image: \"node:%s\"", "image: %s/%[1]s:%[1]s", "sidecarImage: %s", "sidecarImage: x/%s:1", "image: a/%s-b:%[1]s", "image: node:26-%s", "image: node:%s@sha256:%[1]s", "image: node@%s",
		"image: %s", "image: %s/node:26.1.0", "image: %s:26.1.0", "image: {repository: %s, tag: 1}", "image: {repository: node, tag: %s}",
		"image: {repository: node, registry: %s}", "image: {repository: node, digest: %s}", "repository: node\nversion: %s",
		"image: \"a/\\\n  %s\"", "image: \"node:\\\n  %s\"", "image: >-\n  node:%s", "%s", "a: %s", "a: *%s", "a: &%s 1", "a: !%s 1", "a: {%s", "image: [%s",
		"apiVersion: %s\nkind: Pod", "apiVersion: v1\nkind: %s", "apiVersion: \"\\\n  %s\"\nkind: Pod", "apiVersion: x {{ .y }}\nkind: %s",
		"apiVersion: eksctl.io/v1\nkind: ClusterConfig\nmetadata: {version: %s}",
		"args: [--feature-gates=%s]", "args: [--feature-gates=%s=true]", "args: [--feature-gates, %s]", "featureGates: {%s: true}",
		"featureGates: {A: %s}", "featureGates: %s", "image: \"%s", "a: |\n  image: %s\n  repository: x-%[1]s", "a: >\n  image: %s\n\n  image: b", "x: }\n  image: \"%s\n- image: {a: %[1]s", "a: |\n  --feature-gates=%s=true\n  image: node:%[1]s\n  image: %[1]s",
		"images:\n  - {name: %s, newTag: %[1]s}", "image: node:{{ .Values.none | default %[2]s }}", "x: [\nimage: node:%s\n image: %[1]s: b: c\nkind: %[1]s",
		"- {op: add, path: /a/image, value: \"node:%s\"}", "- {op: add, path: /a/image, value: \"%s\"}", "- {op: add, path: /%s/image, value: \"%[1]s:1\"}",
		"patch: |\n  - op: replace\n    path: /a/image\n    value: %s", "patch: |\n  image: node:%s\n  a: %[1]s", "patch: |\n  image: %s\n   a: *%[1]s", "patch: \"image: %s/node:%[1]s\\na: %[1]s\"",
		"patch: |\n  apiVersion: %s\n  kind: %[1]s\n  featureGates: {%[1]s: true}", "patches:\n  - '[{\"op\": \"add\", \"path\": \"/a/%s\", \"value\": {\"image\": \"%[1]s\"}}]'",
		"{{ if 1 }}\nimage: node:%s\n{{ end }}", "image: {{ if 1 }}node:%s{{ else }}%[1]s{{ end }}",
	} {
		for _, key := range []string{
			".Values.apiToken", "$.Values.db.password", ".Values.image.pullSecret", ".Values.apiToken | quote",
			".Values.tokens.github", ".Values.tokens.dockerhub", ".Values.signingKeyForImage", ".Values.argocd.repo | quote", ".Values.argocd.repo",
			".Values.x.image", ".Values.x.registry", ".Values.x.tag", ".Values.x.webRepository", ".Values.x.name", ".Values.x.kind", ".Values.x.secretKind", ".Values.x.apiVersion",
		} {
			bare := strings.TrimSuffix(key, " | quote")
			content := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(template, "%[2]s", bare), "%[1]s", "{{ "+key+" }}"), "%s", "{{ "+key+" }}")
			isImageKey := strings.HasPrefix(bare, ".Values.x.") || bare == ".Values.argocd.repo" || bare == ".Values.signingKeyForImage"
			for _, secret := range secrets {
				if isImageKey && (secret == "a/canary" || secret == "canary") {
					continue // the form of an image: shown for a key that says it is one
				}
				got := extract(t, files{
					"c/Chart.yaml": "name: c\n",
					"c/values.yaml": fmt.Sprintf("apiToken: %q\ndb: {password: %[1]q}\nimage: {pullSecret: %[1]q}\n"+
						"tokens: {github: %[1]q, dockerhub: %[1]q}\nsigningKeyForImage: %[1]q\nargocd: {repo: %[1]q}\n"+
						"x: {image: %[1]q, registry: %[1]q, tag: %[1]q, webRepository: %[1]q, name: %[1]q, kind: %[1]q, secretKind: %[1]q, apiVersion: %[1]q}\n", secret),
					"c/templates/a.yaml":    content + "\n",
					"c/templates/_part.tpl": "{{ define \"x\" }}\n" + content + "\n{{ end }}\n",
				})
				shown := ""
				for _, c := range got.components {
					if c.Hidden = ""; c.File != "c/values.yaml" { // Hidden is the one field that is never printed
						shown += fmt.Sprintf("%+v\n", c)
					}
				}
				for _, w := range got.warnings {
					if w.File != "c/values.yaml" {
						shown += fmt.Sprintf("%+v\n", w)
					}
				}
				if strings.Contains(strings.ToLower(shown), "canary") || strings.Contains(shown, "c4n4ry") {
					t.Fatalf("%q with %q:\n%s", content, secret, shown)
				}
			}
		}
	}
}

func TestTagThatIsNotAVersionKeepsTheImageAndNamesTheKey(t *testing.T) {
	got := extract(t, chartWith("apiToken: hunter2\n", "image: node:{{ .Values.apiToken }}\n"))
	c := got.only(t, model.KindImage)
	if c.Name != "node" || c.Version != "" || c.Spec.Known() || c.Spec.Reason() != "the value of .Values.apiToken is not a version and is not shown" {
		t.Errorf("got %+v", c)
	}
	got.expectWarnings(t)
}

func TestValuesThatCannotBeSecretsAreResolved(t *testing.T) {
	got := extract(t, chartWith(`tag: 26.1.0-alpine3.20
channel: latest
web: {repository: ghcr.io/acme/web, sidecarImage: ghcr.io/acme/job}
monitor: {apiVersion: monitoring.coreos.com/v1}
global: {imageRegistry: registry.example.com}
workload: {kind: StatefulSet}
api: apps/v1
gates: "NodeSwap=true,KubeletTracing=false"
`, `apiVersion: {{ .Values.api }}
kind: {{ .Values.workload.kind }}
monitor:
  apiVersion: {{ .Values.monitor.apiVersion }}
  kind: ServiceMonitor
  metadata: {}
spec:
  - image: php:{{ .Values.tag }}
  - image: redis:{{ .Values.channel }}
  - image: {{ .Values.web.repository }}:1.2.3
  - image: {{ .Values.web.sidecarImage }}:1.2.3
  - image: {{ .Values.global.imageRegistry }}/envoy:1.2.3
  - args: ["--feature-gates={{ .Values.gates }}"]
`))
	got.expect(t, template, model.KindAPI, want{".Values.api ", "apps/v1/StatefulSet"}, want{".Values.monitor", "monitoring.coreos.com/v1/ServiceMonitor"})
	got.expect(t, template, model.KindImage, want{"php", "php 26.1.0-alpine3.20"}, want{"redis", "redis latest ?"},
		want{"web.repository", "web 1.2.3"}, want{"sidecarImage", "job 1.2.3"}, want{"envoy", "envoy 1.2.3"})
	got.expect(t, template, model.KindFeatureGate, want{"args", "NodeSwap=true"}, want{"args", "KubeletTracing=false"})
	got.expectWarnings(t)
}

func TestImageNameThatIsNotShownCanStillBeMatched(t *testing.T) {
	for _, c := range []struct{ values, template, name, hidden, version string }{
		{"app: {ref: 'ghcr.io/acme/app:1.4.0'}", "image: {{ .Values.app.ref }}", "{{ .Values.app.ref }}", "ghcr.io/acme/app", "1.4.0"},
		{"app: {ref: 'ghcr.io/acme/app:1.4.0'}", "image: {{ .Values.app.ref | quote }}", "{{ .Values.app.ref }}", "ghcr.io/acme/app", "1.4.0"},
		{"app: {ref: 'ghcr.io/acme/app:1.4.0'}", "sidecarImage: {{ $.Values.app.ref }}", "{{ .Values.app.ref }}", "ghcr.io/acme/app", "1.4.0"},
		{"app: {ref: 'ghcr.io/acme/app:x9Yz'}", "image: {{ .Values.app.ref }}", "{{ .Values.app.ref }}", "ghcr.io/acme/app", ""},
		{"{registry: ghcr.io, name: acme/app, tag: 1.4.0}", "image: {{ .Values.registry }}/{{ .Values.name }}:{{ .Values.tag }}", "ghcr.io/{{ .Values.name }}", "ghcr.io/acme/app", "1.4.0"},
		{"{name: acme/app, tag: x9Yz}", "image: \"{{ .Values.name }}:{{ .Values.tag }}\"", "{{ .Values.name }}", "docker.io/acme/app", ""},
		{"{name: acme/app, tag: 1.4.0}", "image:\n  repository: {{ .Values.name }}\n  tag: {{ .Values.tag }}", "{{ .Values.name }}", "docker.io/acme/app", "1.4.0"},
		{"{host: ghcr.io}", "image: {{ .Values.host }}/acme/node:26.1.0", "node", "ghcr.io/acme/node", "26.1.0"},
		{"{tokens: {github: hunter2}}", "image: node:{{ .Values.tokens.github }}", "node", "", ""},
		{"{hooks: {signingKeyForImage: hunter2}}", "image: {{ .Values.hooks.signingKeyForImage }}:1.2", "{{ .Values.hooks.signingKeyForImage }}", "docker.io/library/hunter2", "1.2"},
		{"{a: app}", "x: {{ include \"x\" . }}\nimage: acme/{{ .Values.a }}-{{ .Release.Name }}:1", "", "", ""},
	} {
		got := extract(t, chartWith(c.values+"\n", c.template+"\n"))
		if c.name == "" {
			got.expect(t, template, model.KindImage)
			continue
		}
		image := got.only(t, model.KindImage)
		if image.Partial || image.Name != c.name || image.Hidden != c.hidden || image.Version != c.version || image.Spec.Known() != (c.version != "") {
			t.Errorf("%s: got %+v", c.template, image)
		}
		got.expectWarnings(t)
	}
}

func TestReasonNamesTheKeyOfTheTag(t *testing.T) {
	got := extract(t, chartWith("{name: acme/app, token: x9Yz}\n", "image: {{ .Values.name }}:{{ .Values.token }}\n"))
	if reason := got.only(t, model.KindImage).Spec.Reason(); reason != "the value of .Values.token is not a version and is not shown" {
		t.Errorf("got %q", reason)
	}
	got = extract(t, chartWith("ref: acme/app:x9Yz\n", "image: {{ .Values.ref }}\n"))
	if reason := got.only(t, model.KindImage).Spec.Reason(); reason != "the tag in the value of .Values.ref is not a version and is not shown" {
		t.Errorf("got %q", reason)
	}
}

func TestOverrideDoesNotShowARepositoryThatIsNotAnImage(t *testing.T) {
	for _, base := range []string{"a: {repository: 'x$CANARY'}", "a: {repository: CANARY/app}", "a: {image: CANARY/app}", "a: {repository: app, registry: 'u$CANARY'}", "a: {repository: 'https://u:CANARY@h/x'}"} {
		got := extract(t, files{"values.yaml": base + "\n", "values-prod.yaml": "a: {tag: 1.2.3}\n"})
		for _, c := range got.components {
			if c.Hidden = ""; c.File == "values-prod.yaml" && strings.Contains(strings.ToUpper(fmt.Sprintf("%+v", c)), "CANARY") {
				t.Errorf("%s: %+v", base, c)
			}
		}
		for _, w := range got.warnings {
			if w.File == "values-prod.yaml" && strings.Contains(w.Message, "CANARY") {
				t.Errorf("%s: %+v", base, w)
			}
		}
	}
	got := extract(t, files{"values.yaml": "a: {repository: ACME/app}\n", "values-prod.yaml": "a: {tag: 1.2.3}\n"})
	for _, c := range got.components {
		if c.File == "values-prod.yaml" && (c.Name != "{{ .Values.a.repository }}" || c.Hidden != "docker.io/acme/app" || c.Version != "1.2.3") {
			t.Errorf("got %+v", c)
		}
	}
}

func TestNotesQuoteTheTemplateNotTheResolvedText(t *testing.T) {
	got := extract(t, chartWith("web: {repository: ghcr.io/acme/web}\n", `a: |
  image: {{ .Values.web.repository }}:1
b: *x
image: "{{ .Values.web.repository }}
`))
	for _, w := range got.warnings {
		if strings.Contains(w.Message, "ghcr.io") {
			t.Errorf("got %+v", w)
		}
	}
	if len(got.warnings) == 0 {
		t.Error("want a note")
	}
}

func TestHiddenNameThatRepeatsTheValuesFileIsReportedOnce(t *testing.T) {
	got := extract(t, chartWith("image: {name: acme/app, tag: 1.4.0}\n", "image: {{ .Values.image.name }}:{{ .Values.image.tag }}\n"))
	if c := got.only(t, model.KindImage); c.File != "c/values.yaml" {
		t.Errorf("got %+v", c)
	}
}

func TestAliasNameOfABrokenFileIsNotShown(t *testing.T) {
	const values = "image: {repository: node, tag: 26.1.0}\ndb:\n  password: *S3cretAliasValue\n"
	for _, file := range []string{"values.yaml", "a.yaml", "c/Chart.yaml", "c/templates/a.yaml"} {
		got := extract(t, files{file: values})
		if len(got.warnings) != 1 || got.warnings[0].Code != model.WarnParse || got.warnings[0].Line != 1 ||
			!strings.HasSuffix(got.warnings[0].Message, "unknown anchor referenced") {
			t.Errorf("%s: got %+v", file, got.warnings)
		}
	}
}
