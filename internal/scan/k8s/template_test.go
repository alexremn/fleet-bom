// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

// chartWith is a chart with one template.
func chartWith(values, template string) files {
	return files{
		"c/Chart.yaml":       "name: web\nversion: 1.0.0\nappVersion: 3.8.2\n",
		"c/values.yaml":      values,
		"c/templates/a.yaml": template,
	}
}

const template = "c/templates/a.yaml"

func TestPipelinesThatAreResolvedFromTheChart(t *testing.T) {
	const values = `
repo: acme/node
tag: 26.1.0
zero: 0
no: false
empty: ""
none:
base: &b {name: php}
merged: {<<: *b, tag: "8.2"}
list: [1]
`
	for action, version := range map[string]string{
		`{{ .Values.tag }}`:                                           "26.1.0",
		`{{- .Values.tag -}}`:                                         "26.1.0",
		`{{ $.Values.tag }}`:                                          "26.1.0",
		`{{ .Values.tag | toString | trim }}`:                         "26.1.0",
		`{{ toString .Values.tag }}`:                                  "26.1.0",
		`{{ .Values.merged.tag }}`:                                    "8.2",
		`{{ .Chart.AppVersion }}`:                                     "3.8.2",
		`{{ .Chart.Version }}`:                                        "1.0.0",
		`{{ "27.0.0" }}`:                                              "27.0.0",
		`{{ 27 }}`:                                                    "27",
		`{{ .Values.tag | default .Chart.AppVersion }}`:               "26.1.0",
		`{{ .Values.empty | default "27.1" }}`:                        "27.1",
		`{{ .Values.gone | default "27.1" }}`:                         "27.1",
		`{{ .Values.gone.deeper | default "27.1" }}`:                  "27.1",
		`{{ .Values.none | default 27 }}`:                             "27",
		`{{ .Values.zero | default "27.1" }}`:                         "27.1",
		`{{ .Values.no | default "27.1" }}`:                           "27.1",
		`{{ default .Chart.AppVersion .Values.empty }}`:               "3.8.2",
		`{{ default "27" .Values.tag }}`:                              "26.1.0",
		`{{ (.Values.empty | default "27.1") }}`:                      "27.1",
		`{{ .Values.empty | default .Values.gone | default "27.1" }}`: "27.1",
		// not resolved
		`{{ .Values.empty }}`:                          "?",
		`{{ .Values.gone }}`:                           "?",
		`{{ .Values.list }}`:                           "?",
		`{{ .Values.tag.deeper | default "27.1" }}`:    "?",
		`{{ .Release.Name }}`:                          "?",
		`{{ include "tag" . }}`:                        "?",
		`{{ template "tag" . }}`:                       "?",
		`{{ .Values.tag | trimPrefix "v" }}`:           "?",
		`{{ printf "%s" .Values.tag }}`:                "?",
		`{{ .Values.gone | default (include "x" .) }}`: "?",
	} {
		got := extract(t, chartWith(values, "image: \"redis:"+action+"\"\n"))
		got.expect(t, template, model.KindImage, want{"redis", "redis " + version})
		got.expectWarnings(t)
	}
}

func TestQuotingFunctionsWriteTheQuotes(t *testing.T) {
	got := extract(t, chartWith("textImage: 'a: b # c'\n", `one: {{ .Values.textImage | quote }}
two: {{ squote .Values.textImage }}
image: {{ "redis:7.2" | quote }}
`))
	got.expect(t, template, model.KindImage, want{"image", "redis 7.2"})
	got.expectWarnings(t)
}

func TestDotIsNotTheChartInsideRangeAndWith(t *testing.T) {
	got := extract(t, chartWith("tag: 26.1.0\n", `{{- with .Values.sidecar }}
a: {image: "node:{{ .Values.tag }}"}
b: {image: "php:{{ $.Values.tag }}"}
{{- else }}
c: {image: "redis:{{ .Values.tag }}"}
{{- end }}
{{- range .Values.list }}
d: {image: "ruby:{{ .Values.tag }}"}
{{- end }}
e: {image: "python:{{ .Values.tag }}"}
`))
	got.expect(t, template, model.KindImage,
		want{"node", "node ?"}, want{"php", "php 26.1.0"}, want{"redis", "redis 26.1.0"}, want{"ruby", "ruby ?"}, want{"python", "python 26.1.0"})
}

func TestBothBranchesOfAnIfAreKept(t *testing.T) {
	got := extract(t, chartWith("", `{{- if .Capabilities.APIVersions.Has "policy/v1" }}
apiVersion: policy/v1
{{- else if .x }}
apiVersion: policy/v1beta1
{{- else }}
apiVersion: extensions/v1beta1
{{- end }}
kind: PodDisruptionBudget
spec:
  {{- if .Values.alpine }}
  image: node:26.1.0-alpine
  {{- else }}
  image: node:24.1.0
  {{- end }}
`))
	got.expect(t, template, model.KindAPI,
		want{"policy/v1\n", "policy/v1/PodDisruptionBudget"},
		want{"policy/v1beta1", "policy/v1beta1/PodDisruptionBudget"},
		want{"extensions/v1beta1", "extensions/v1beta1/PodDisruptionBudget"})
	got.expect(t, template, model.KindImage, want{"alpine\n", "node 26.1.0-alpine"}, want{"24.1.0", "node 24.1.0"})
	got.expectWarnings(t)
}

func TestWholeManifestsInBranchesKeepTheirPairs(t *testing.T) {
	got := extract(t, chartWith("", `{{- if .Values.cron }}
apiVersion: batch/v1beta1
kind: CronJob
{{- else }}
apiVersion: apps/v1
kind: Deployment
{{- end }}
`))
	got.expect(t, template, model.KindAPI, want{"batch", "batch/v1beta1/CronJob"}, want{"apps", "apps/v1/Deployment"})
}

func TestEveryAlternativeOfAnInlineConditionIsRead(t *testing.T) {
	got := extract(t, chartWith("", `apiVersion: v1
kind: Pod
a:
  image: {{ if .Values.old }}node:24.1.0{{ else if .Values.lts }}node:26.1.0{{ else }}php:8.2{{ end }}
b:
  image: "{{ with .Values.registry }}{{ . }}/{{ end }}redis:7.2"
c:
  image: "ruby:3.3{{ if .Values.slim }}-slim{{ end }}"
args: ["--v=2"{{ if .Values.swap }}, "--feature-gates=NodeSwap=true"{{ end }}]
d: x{{ if .Values.e }}
e:
  image: python:3.12{{ end }}
`))
	got.expect(t, template, model.KindImage,
		want{"php", "node 24.1.0"}, want{"php", "node 26.1.0"}, want{"php", "php 8.2"},
		want{"redis", "redis 7.2"}, want{"ruby", "ruby 3.3"}, want{"ruby", "ruby 3.3-slim"}, want{"python", "python 3.12"})
	got.expect(t, template, model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
	got.expectWarnings(t)
}

func TestBlocksAreDroppedAndTheRestKeepsItsLines(t *testing.T) {
	got := extract(t, chartWith("", `{{- $name := include "x" . -}}
{{/* a
comment */}}
apiVersion: v1
kind: Pod
metadata:
  labels: {{- include "labels" . | nindent 4 }}
  annotations: {{ toYaml .Values.a | nindent 4 }}
  {{- with .Values.extra }}
  {{- toYaml . | nindent 2 }}
  {{- end }}
spec:
  {{ include "more" . }}
  resources: {{ .Values.resources | toYaml | trim | nindent 4 }}
  list:
    -{{- include "item" . }}
  containers:
    - name: {{ $name }}
      image: node:26.1.0
`))
	got.expect(t, template, model.KindImage, want{"node", "node 26.1.0"})
	got.expect(t, template, model.KindAPI, want{"apiVersion", "v1/Pod"})
	got.expectWarnings(t)
}

func TestTemplatedImageNameIsANoteAndTemplatedTagIsUnknown(t *testing.T) {
	got := extract(t, chartWith("", `a: {{ .Values.a }}
image: "{{ include "web.image" . }}"
b:
  image: {{ include "x" . }}/node:{{ .Values.tag }}
c:
  image:
    {{- include "web.image" . | nindent 4 }}
`))
	got.expect(t, template, model.KindImage, want{"/node", "node ?"})
	got.expectWarnings(t,
		`unresolved c/templates/a.yaml:2 image name is templated: {{ include "web.image" . }}`,
		"unresolved c/templates/a.yaml:7 image name is templated: {{- include \"web.image\" . | nindent 4 }}")
	c := got.only(t, model.KindImage)
	if c.Raw != `{{ include "x" . }}/node:{{ .Values.tag }}` || c.Spec.Reason() != "tag not resolved statically" {
		t.Errorf("got %+v", c)
	}
}

func TestTemplatedAPIVersionIsANote(t *testing.T) {
	got := extract(t, chartWith("", "apiVersion: {{ include \"pdb.apiVersion\" . }}\nkind: PodDisruptionBudget\n"))
	got.expect(t, template, model.KindAPI)
	got.expectWarnings(t, `unresolved c/templates/a.yaml:1 apiVersion of PodDisruptionBudget is templated: {{ include "pdb.apiVersion" . }}`)
}

func TestDocumentThatCannotBeRepairedIsReadLineByLine(t *testing.T) {
	got := extract(t, chartWith("", `apiVersion: v1
kind: Pod
---
apiVersion: apps/v1
kind: Deployment
spec:
  image: node:{{ .Values.x }}
    broken: here
  initContainers:
  - image: php:8.2
  command:
  - --feature-gates=NodeSwap=true
  featureGates:
    KubeletTracing: true
`))
	got.expect(t, template, model.KindImage, want{"node", "node ?"}, want{"php", "php 8.2"})
	got.expect(t, template, model.KindAPI, want{"apiVersion: v1\n", "v1/Pod"}, want{"apps/v1", "apps/v1/Deployment"})
	got.expect(t, template, model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"}, want{"KubeletTracing", "KubeletTracing=true"})
	if len(got.warnings) != 1 || got.warnings[0].Code != model.NoteFallback {
		t.Errorf("got %+v", got.warnings)
	}
}

func TestBracesOfAnotherTemplateLanguageArePlainText(t *testing.T) {
	got := extract(t, files{"workflow.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Workflow
spec:
  a: {image: "node:{{inputs.parameters.node-tag}}"}
  b: {image: "php:8.2"}
  c: {image: "{{=workflow.image-name}}"}
`})
	got.expect(t, "workflow.yaml", model.KindImage, want{"node-tag", "node ?"}, want{"php", "php 8.2"})
	got.expectWarnings(t, "unresolved workflow.yaml:6 image name is not static: {{=workflow.image-name}}")
}

func TestNothingIsResolvedOutsideAChart(t *testing.T) {
	got := extract(t, files{
		"values.yaml": "tag: 26.1.0\n",
		"app.yaml":    "apiVersion: v1\nkind: Pod\nimage: node:{{ .Values.tag | default \"24\" }}\n",
	})
	got.expect(t, "app.yaml", model.KindImage, want{"node", "node ?"})
}

func TestDefinedTemplatesAreRead(t *testing.T) {
	got := extract(t, chartWith("tag: 26.1.0\n", `{{- define "web.sidecar" }}
- name: sidecar
  image: node:26.2.0
{{- end }}
{{- define "web.other" -}}
image: "php:{{ .Values.tag }}"
{{- end }}
kind: Pod
apiVersion: v1
`))
	got.expect(t, template, model.KindImage, want{"node", "node 26.2.0"}, want{"php", "php 26.1.0"})
	got.expect(t, template, model.KindAPI, want{"apiVersion", "v1/Pod"})
}

func TestTemplateImageEqualToAValuesImageIsReportedOnce(t *testing.T) {
	got := extract(t, chartWith(`image: {repository: ghcr.io/acme/web, tag: ""}
node: {registry: "", repository: node, tag: 26.1.0}
proxy: envoyproxy/envoy:v1.31.0
proxyImage: envoyproxy/envoy:v1.31.0
`, `a: {image: "{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}"}
b: {image: "{{ .Values.node.registry }}/{{ .Values.node.repository }}:{{ .Values.node.tag }}"}
c: {image: {{ .Values.proxyImage | quote }}}
d: {image: "{{ .Values.node.repository }}:24.1.0"}
e: {image: node:26.1.0}
`))
	got.expect(t, "c/values.yaml", model.KindImage, want{"acme/web", "web 3.8.2"}, want{"node:", "node 26.1.0"}, want{"proxyImage", "envoy v1.31.0"})
	// e is written in the template itself: changing values.yaml does not fix it.
	got.expect(t, template, model.KindImage, want{"d: {", "node 24.1.0"}, want{"e: {image: node:26", "node 26.1.0"})
}

func TestTemplatesWithoutKubernetesMarkersAreRead(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":              "name: c\n",
		"c/templates/part.yaml":     "image: node:26.1.0\n",
		"c/templates/x-values.yaml": "image: \"php:{{ .Chart.Name }}\"\n",
		"c/templates/_part.yaml":    "image: redis:7.2\n",
	})
	got.expect(t, "c/templates/part.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expect(t, "c/templates/x-values.yaml", model.KindImage, want{"php", "php c ?"})
	got.expect(t, "c/templates/_part.yaml", model.KindImage, want{"redis", "redis 7.2"})
}

func TestRawStringLiteralKeepsItsLines(t *testing.T) {
	got := extract(t, chartWith("", "{{`apiVersion: v1\nkind: Pod\nnote: \"{{ $x }}\"\nimage: node:26.1.0\n`}}\n"))
	got.expect(t, template, model.KindImage, want{"node", "node 26.1.0"})
}

func TestDeeplyNestedTemplateEndsWithAWarning(t *testing.T) {
	const depth = 600_000
	got := extract(t, files{"a.yaml": "apiVersion: v1\nkind: Pod\nimage: node:26.1.0\n" +
		strings.Repeat("{{if 1}}", depth) + strings.Repeat("{{end}}", depth)})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
	if len(got.warnings) == 0 || !got.warnings[0].Incomplete() {
		t.Errorf("got %+v", got.warnings)
	}
}

func TestHelmCreateScaffold(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml": "apiVersion: v2\nname: web\ntype: application\nversion: 0.1.0\nappVersion: \"1.16.0\"\n",
		"c/values.yaml": `replicaCount: 1
image:
  repository: nginx
  pullPolicy: IfNotPresent
  tag: ""
podAnnotations: {}
ingress:
  hosts:
    - host: chart-example.local
volumes: []
`,
		template: `{{- if .Values.enabled -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "web.fullname" . }}
  labels:
    {{- include "web.labels" . | nindent 4 }}
spec:
  {{- if not .Values.autoscaling.enabled }}
  replicas: {{ .Values.replicaCount }}
  {{- end }}
  template:
    metadata:
      {{- with .Values.podAnnotations }}
      annotations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
    spec:
      {{- with .Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      serviceAccountName: {{ include "web.serviceAccountName" . }}
      containers:
        - name: {{ .Chart.Name }}
          {{- with .Values.securityContext }}
          securityContext:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          image: "{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}"
          imagePullPolicy: {{ .Values.image.pullPolicy }}
          ports:
            - name: http
              containerPort: {{ .Values.service.port }}
          {{- with .Values.livenessProbe }}
          livenessProbe:
            {{- toYaml . | nindent 12 }}
          {{- end }}
        - name: sidecar
          image: node:26.2.0-alpine
      {{- with .Values.volumes }}
      volumes:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end }}
`,
	})
	got.expect(t, "c/values.yaml", model.KindImage, want{"tag:", "nginx 1.16.0"})
	got.expect(t, template, model.KindImage, want{"26.2.0", "node 26.2.0-alpine"})
	got.expect(t, template, model.KindAPI, want{"apps/v1", "apps/v1/Deployment"})
	got.expectWarnings(t)
}

func TestDroppedBlockDoesNotJoinTheLinesAroundIt(t *testing.T) {
	got := extract(t, chartWith("", `apiVersion: v1
kind: Pod
a: 1
{{- include "block" . | nindent 0 -}}
image: node:26.1.0
labels: {{- include "labels" . | nindent 2 -}}
---
image: php:8.2
`))
	got.expect(t, template, model.KindImage, want{"node", "node 26.1.0"}, want{"php", "php 8.2"})
	got.expect(t, template, model.KindAPI, want{"apiVersion", "v1/Pod"})
	got.expectWarnings(t)
}

func TestRawOfATemplatedImageHasNeitherQuotesNorComment(t *testing.T) {
	got := extract(t, chartWith("", `a: {image: "php:{{ .Values.a }}"}
image: "node:{{ .Values.tag | default .Values.b }}" # pinned "later"
b:
  image: redis:{{ .Values.tag }} # {"$imagepolicy": "x"}
`))
	raw := map[string]string{}
	for _, c := range got.components {
		raw[c.Name] = c.Raw
	}
	if raw["node"] != "node:{{ .Values.tag | default .Values.b }}" || raw["redis"] != "redis:{{ .Values.tag }}" || raw["php"] != "php:{{ .Values.a }}" {
		t.Errorf("got %q", raw)
	}
}
