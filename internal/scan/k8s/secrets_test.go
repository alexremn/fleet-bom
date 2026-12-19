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
	secrets := []string{"CANARY", "canary", "26-CANARY", "26.1.0-c4n4rycanary", "1.2.3+CANARY", "a/canary", "canary:CANARY", "CANARY=true", "u:canary@h", "canary\nkind: canary", "v1CANARY", "ghcr.io/canary/canary:canary", "ghcr.io/canary/node:CANARY"}
	for _, template := range []string{
		"image: node:%s", "image: \"node:%s\"", "image: %s/%[1]s:%[1]s", "sidecarImage: %s", "sidecarImage: x/%s:1", "image: a/%s-b:%[1]s", "image: node:26-%s", "image: node:%s@sha256:%[1]s", "image: node@%s",
		"image: %s", "image: %s/node:26.1.0", "image: %s:26.1.0", "image: {repository: %s, tag: 1}", "image: {repository: node, tag: %s}",
		"image: {repository: node, registry: %s}", "image: {repository: node, digest: %s}", "repository: node\nversion: %s",
		"image: \"a/\\\n  %s\"", "image: \"node:\\\n  %s\"", "image: >-\n  node:%s", "%s", "a: %s", "a: *%s", "a: &%s 1", "a: !%s 1", "a: {%s", "image: [%s",
		"apiVersion: %s\nkind: Pod", "apiVersion: v1\nkind: %s", "apiVersion: \"\\\n  %s\"\nkind: Pod", "apiVersion: x {{ .y }}\nkind: %s",
		"apiVersion: eksctl.io/v1\nkind: ClusterConfig\nmetadata: {version: %s}",
		"args: [--feature-gates=%s]", "args: [--feature-gates=%s=true]", "args: [--feature-gates, %s]", "featureGates: {%s: true}",
		"featureGates: {A: %s}", "featureGates: %s", "a: |\n  --feature-gates=%s=true\n  image: node:%[1]s\n  image: %[1]s",
		"images:\n  - {name: %s, newTag: %[1]s}", "image: node:{{ .Values.none | default %[2]s }}", "x: [\nimage: node:%s\n image: %[1]s: b: c\nkind: %[1]s",
		"{{ if 1 }}\nimage: node:%s\n{{ end }}", "image: {{ if 1 }}node:%s{{ else }}%[1]s{{ end }}",
	} {
		for _, key := range []string{".Values.apiToken", "$.Values.db.password", ".Values.image.pullSecret", ".Values.apiToken | quote"} {
			bare := strings.TrimSuffix(key, " | quote")
			content := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(template, "%[2]s", bare), "%[1]s", "{{ "+key+" }}"), "%s", "{{ "+key+" }}")
			for _, secret := range secrets {
				got := extract(t, files{
					"c/Chart.yaml":          "name: c\n",
					"c/values.yaml":         fmt.Sprintf("apiToken: %q\ndb: {password: %[1]q}\nimage: {pullSecret: %[1]q}\n", secret),
					"c/templates/a.yaml":    content + "\n",
					"c/templates/_part.tpl": "{{ define \"x\" }}\n" + content + "\n{{ end }}\n",
				})
				for i := range got.components {
					got.components[i].Hidden = "" // the one field that is never printed
				}
				shown := fmt.Sprintf("%+v %+v", got.components, got.warnings)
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
img: node:26.2.0
web: {repository: ghcr.io/acme/web, imageName: ghcr.io/acme/job}
hub: registry.example.com
workload: {kind: StatefulSet}
api: apps/v1
gates: "NodeSwap=true,KubeletTracing=false"
`, `apiVersion: {{ .Values.api }}
kind: {{ .Values.workload.kind }}
spec:
  - image: php:{{ .Values.tag }}
  - image: redis:{{ .Values.channel }}
  - image: {{ .Values.img }}
  - image: {{ .Values.web.repository }}:1.2.3
  - image: {{ .Values.web.imageName }}:1.2.3
  - image: {{ .Values.hub }}/envoy:1.2.3
  - args: ["--feature-gates={{ .Values.gates }}"]
`))
	got.expect(t, template, model.KindAPI, want{"apiVersion", "apps/v1/StatefulSet"})
	got.expect(t, template, model.KindImage, want{"php", "php 26.1.0-alpine3.20"}, want{"redis", "redis latest ?"}, want{"img", "node 26.2.0"},
		want{"web.repository", "web 1.2.3"}, want{"imageName", "job 1.2.3"}, want{"envoy", "envoy 1.2.3"})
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
