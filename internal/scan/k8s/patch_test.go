// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestImageSetByAnOperationInAPatchFileIsRead(t *testing.T) {
	for name, content := range (files{
		"replace":            "- op: replace\n  path: /spec/template/spec/containers/0/image\n  value: node:26.1.0\n",
		"add":                "- op: add\n  path: /spec/template/spec/containers/0/image\n  value: node:26.1.0\n",
		"path after value":   "- value: node:26.1.0\n  path: /spec/template/spec/containers/0/image\n  op: replace\n",
		"path on a new line": "- op: replace\n  path: >-\n    /spec/containers/0/image\n  value: node:26.1.0\n",
		"other operations":   "- op: remove\n  path: /spec/replicas\n- op: test\n  path: /spec/containers/0/image\n  value: php:8.1\n- op: replace\n  path: /spec/containers/0/image\n  value: node:26.1.0\n",
		"other key":          "- op: replace\n  path: /spec/sidecarImage\n  value: node:26.1.0\n",
		"a container":        "- op: add\n  path: /spec/template/spec/containers/-\n  value:\n    name: web\n    image: node:26.1.0\n",
		"containers":         "- op: add\n  path: /spec/template/spec/initContainers\n  value:\n    - name: web\n      image: node:26.1.0\n",
		"a larger object":    "- op: replace\n  path: /spec/template\n  value: {spec: {containers: [{image: node:26.1.0}]}}\n",
		"image as a mapping": "- op: add\n  path: /spec/values/image\n  value: {repository: node, tag: 26.1.0}\n",
		"image of Argo CD":   "- op: add\n  path: /spec/source/kustomize/images/-\n  value: web=node:26.1.0\n",
		"image of Kustomize": "- op: add\n  path: /spec/images/-\n  value: {name: web, newName: node, newTag: 26.1.0}\n",
		"several documents":  "- op: remove\n  path: /spec/replicas\n---\n- op: replace\n  path: /spec/containers/0/image\n  value: node:26.1.0\n",
		"JSON":               "[\n  {\"op\": \"remove\", \"path\": \"/spec/replicas\"},\n  {\"op\": \"replace\", \"path\": \"/spec/containers/0/image\",\n   \"value\": \"node:26.1.0\"}\n]\n",
		"compact JSON":       "[{\"op\":\"replace\",\"path\":\"/spec/containers/0/image\",\"value\":\"node:26.1.0\"}]",
		"CRLF":               "- op: replace\r\n  path: /spec/containers/0/image\r\n  value: node:26.1.0\r\n",
	}) {
		t.Run(name, func(t *testing.T) {
			got := extract(t, files{"patch-image.yaml": content})
			got.expect(t, "patch-image.yaml", model.KindImage, want{"node", "node 26.1.0"})
			got.expectWarnings(t)
		})
	}
}

// patches holds one patch per style of string; every image has a line of its own
// or is on the line of the patch.
const patches = `resources: [web.yaml]
patches:
  - target: {kind: Deployment, name: web}
    patch: |-
      - op: replace
        path: /spec/template/spec/containers/0/image
        value: node:26.1.0

      - op: add
        path: /spec/template/spec/containers/-
        value:
          name: proxy
          image: envoyproxy/envoy:v1.31.0
  - target: {kind: Deployment}
    patch: |2

        - op: replace
          path: /spec/template/spec/containers/0/image
          value: php:8.2
  - patch: >
      - op: replace
        path: /spec/template/spec/containers/0/image
        value: python:3.12
  - patch: "- op: replace\n  path: /spec/template/spec/containers/0/image\n  value: ruby:3.3"
  - patch: '[{"op": "replace", "path": "/spec/template/spec/containers/0/image", "value": "redis:7.2"}]'
  - patch: "[{\"op\": \"add\", \"path\": \"/spec/template/spec/containers/-\", \"value\": {\"image\": \"nginx:1.27\"}}]"
  - patch: '[
      {"op": "replace", "path": "/spec/template/spec/containers/0/image",
       "value": "golang:1.26"}
      ]'
  - patch: "- op: replace\n\
      \  path: /spec/template/spec/containers/0/image\n\
      \  value: \"rust:1.90\""
  - patch: |-
      apiVersion: apps/v1
      kind: Deployment
      metadata: {name: web}
      spec:
        template:
          spec:
            containers:
              - name: web
                image: busybox:1.36
              - name: old
                $patch: delete
  - patch: "apiVersion: batch/v1beta1\nkind: CronJob\nmetadata: {name: x}\nspec: {image: 'alpine:3.20'}"
`

var imagesOfPatches = []want{
	{"node:26.1.0", "node 26.1.0"}, {"envoyproxy", "envoy v1.31.0"}, {"php", "php 8.2"}, {"python", "python 3.12"},
	{"ruby", "ruby 3.3"}, {"redis", "redis 7.2"}, {"nginx", "nginx 1.27"}, {"golang", "go 1.26"}, {"rust", "rust 1.90"},
	{"busybox", "busybox 1.36"}, {"alpine", "alpine 3.20"},
}

func TestInlinePatchesAreReadAtTheirLine(t *testing.T) {
	for name, content := range (files{
		"Unix":    patches,
		"Windows": strings.ReplaceAll(patches, "\n", "\r\n"),
	}) {
		t.Run(name, func(t *testing.T) {
			got := extract(t, files{"kustomization.yaml": content})
			got.expect(t, "kustomization.yaml", model.KindImage, imagesOfPatches...)
			got.expect(t, "kustomization.yaml", model.KindAPI,
				want{"apiVersion: apps/v1", "apps/v1/Deployment"}, want{"batch/v1beta1", "batch/v1beta1/CronJob"})
			got.expectWarnings(t)
			for _, c := range got.components {
				if c.Kind == model.KindImage && !strings.HasSuffix(c.Raw, ":"+c.Version) {
					t.Errorf("Raw = %q", c.Raw)
				}
			}
		})
	}
}

func TestPatchesOfEveryToolAreRead(t *testing.T) {
	const operation = "[{op: replace, path: /spec/template/spec/containers/0/image, value: 'node:26.1.0'}]"
	const manifest = "{apiVersion: apps/v1, kind: Deployment, spec: {containers: [{image: 'node:26.1.0'}]}}"
	for name, content := range (files{
		"patchesJson6902":         "patchesJson6902:\n  - target: {kind: Deployment}\n    patch: |-\n      PATCH\n",
		"patchesStrategicMerge":   "patchesStrategicMerge:\n  - web.yaml\n  - |-\n    PATCH\n",
		"Argo CD":                 "apiVersion: argoproj.io/v1alpha1\nkind: Application\nspec:\n  source:\n    kustomize:\n      patches:\n        - patch: |-\n            PATCH\n",
		"Argo CD, sources":        "apiVersion: argoproj.io/v1alpha1\nkind: Application\nspec:\n  sources:\n    - kustomize:\n        patches:\n          - patch: |-\n              PATCH\n",
		"Argo CD, template patch": "apiVersion: argoproj.io/v1alpha1\nkind: ApplicationSet\nspec:\n  templatePatch: |\n    PATCH\n",
		"Flux Kustomization":      "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nspec:\n  patches:\n    - patch: |\n        PATCH\n",
		"Flux HelmRelease":        "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nspec:\n  postRenderers:\n    - kustomize:\n        patches:\n          - patch: |\n              PATCH\n",
		"Kustomize transformer":   "apiVersion: builtin\nkind: PatchJson6902Transformer\njsonOp: |-\n  PATCH\n",
		"Kyverno":                 "apiVersion: kyverno.io/v1\nkind: ClusterPolicy\nspec:\n  rules:\n    - mutate:\n        patchesJson6902: |-\n          PATCH\n",
	}) {
		for kind, patch := range map[string]string{"operations": operation, "strategic merge": manifest} {
			t.Run(name+", "+kind, func(t *testing.T) {
				got := extract(t, files{"a.yaml": strings.ReplaceAll(content, "PATCH", patch)})
				got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
				got.expectWarnings(t)
			})
		}
	}
}

func TestOperationsThatAreNoStringAreRead(t *testing.T) {
	got := extract(t, files{
		"flux.yaml": `apiVersion: helm.toolkit.fluxcd.io/v2beta1
kind: HelmRelease
spec:
  postRenderers:
    - kustomize:
        patchesJson6902:
          - target: {kind: Deployment}
            patch:
              - op: replace
                path: /spec/template/spec/containers/0/image
                value: node:26.1.0
`,
		"capi.yaml": `apiVersion: cluster.x-k8s.io/v1beta1
kind: ClusterClass
spec:
  patches:
    - definitions:
        - jsonPatches:
            - {op: add, path: /spec/template/spec/image, value: "php:8.2"}
`,
	})
	got.expect(t, "flux.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expect(t, "capi.yaml", model.KindImage, want{"php", "php 8.2"})
	got.expectWarnings(t)
}

func TestGatesInPatchesAreReadOnce(t *testing.T) {
	const operations = `- op: add
  path: /spec/template/spec/containers/0/args/-
  value: --feature-gates=NodeSwap=true
- op: replace
  path: /spec/template/spec/containers/0/command
  value: [kubelet, --feature-gates=KubeletTracing=false]
- op: add
  path: /spec/kubelet/featureGates
  value:
    JobManagedBy: true
- op: add
  path: /spec/kubelet/featureGates/Structured
  value: true
- op: add
  path: /spec/apiServer/extraArgs/feature-gates
  value: "CRDValidation=true"
`
	gates := []want{{"NodeSwap", "NodeSwap=true"}, {"KubeletTracing", "KubeletTracing=false"}, {"JobManagedBy", "JobManagedBy=true"},
		{"Structured", "Structured=true"}, {"CRDValidation", "CRDValidation=true"}}
	got := extract(t, files{
		"patch.yaml":         operations,
		"kustomization.yaml": "patches:\n  - patch: |\n      " + strings.ReplaceAll(operations, "\n", "\n      ") + "\n",
		"merge.yaml":         "patchesStrategicMerge:\n  - |\n    kind: Pod\n    spec:\n      command:\n        - --feature-gates\n        - NodeSwap=true\n",
		"script.yaml":        "patch: |\n  kubelet --feature-gates=NodeSwap=true\n",
	})
	got.expect(t, "patch.yaml", model.KindFeatureGate, gates...)
	got.expect(t, "kustomization.yaml", model.KindFeatureGate, gates...)
	got.expect(t, "merge.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
	got.expect(t, "script.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
	got.expectWarnings(t)
}

func TestListWithPathsAndValuesThatIsNoPatchGivesNothing(t *testing.T) {
	got := extract(t, files{
		"routes.yaml": "# image: x\n- path: /assets/image\n  value: node:26.1.0\n- {op: get, path: /a/image, value: 'node:26.1.0'}\n- {op: test, path: /a/image, value: 'node:26.1.0'}\n- {op: remove, path: /a/image}\n",
		"openapi.yaml": `openapi: 3.0.0
image: {}
paths:
  /pods/image:
    patch:
      requestBody:
        content:
          application/json-patch+json:
            schema: {properties: {op: {enum: [add, replace]}, path: {type: string}, value: {type: string}}}
            example:
              - {op: replace, path: /metadata/image, value: "node:26.1.0"}
`,
		"config.yaml": "- op: add\n  path: /data/image\n  value: node:26.1.0\n",
		"map.yaml":    "patches:\n  - patch: |-\n      kind: ConfigMap\n      data: {image: 'node:26.1.0'}\n",
		"broken.yaml": "- op: add\n  path: /spec/replicas\n  value: [\n",
	})
	if len(got.components)+len(got.warnings) != 0 {
		t.Errorf("got %+v %+v", got.components, got.warnings)
	}
}

func TestBrokenPatchFileWithAnImageMakesTheScanIncomplete(t *testing.T) {
	got := extract(t, files{"patch.yaml": "- op: add\n  path: /spec/containers/0/image\n   value: node:26.1.0\n"})
	got.expectWarnings(t, "parse-error patch.yaml:")
}

func TestPatchThatCannotBeReadIsMentioned(t *testing.T) {
	got := extract(t, files{"kustomization.yaml": `patches:
  - patch: |-
      kind: Deployment
      spec: [
      image: node:26.1.0
  - patch: |-
      - op: replace
        path: /spec/containers/0/image
         value: php:8.2
  - patch: |-
      - op: remove
        path: /spec/replicas
         x: 1
patchesStrategicMerge:
  - |-
    kind: Deployment
    image: "redis:7.2
  - '{"spec": {"containers": [{"image": "ruby:3.3"}]}'
`})
	got.expect(t, "kustomization.yaml", model.KindImage)
	got.expectWarnings(t,
		"unresolved kustomization.yaml:5 image in embedded text is not read: image: node:26.1.0",
		"unresolved kustomization.yaml:6 image in a patch is not read",
		`unresolved kustomization.yaml:17 image in embedded text is not read: image: "redis:7.2`,
		"unresolved kustomization.yaml:18 image in a patch is not read")
}

func TestTextAfterTheEndOfADocumentIsNotLost(t *testing.T) {
	for name, tc := range map[string]struct {
		content  string
		image    []want
		warnings []string
	}{
		"dedented line": {" a: 1\nimage: node:26.1.0\n", []want{{"node", "node 26.1.0"}}, []string{"parse-error a.yaml:"}},
		"JSON values":   {"{\"a\": 1}\n{\"image\": \"node:26.1.0\"}\n", []want{{"node", "node 26.1.0"}}, []string{"parse-error a.yaml:"}},
		"JSON values on one line": {"{\"image\": \"node:26.1.0\"} {\"image\": \"php:8.2\"}\n", []want{{"node", "node 26.1.0"}},
			[]string{"parse-error a.yaml:", "unresolved a.yaml:1 line cannot be read"}},
		"patch": {"patches:\n  - patch: |\n      {kind: Pod}\n      image: node:26.1.0\n", nil,
			[]string{"unresolved a.yaml:4 image in embedded text is not read"}},
		"patch in one line": {`patches: ['{"image":"node:26.1.0"} {"image":"php:8.2"}']` + "\n", nil, []string{"unresolved a.yaml:1 image in a patch is not read"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := extract(t, files{"a.yaml": tc.content})
			got.expect(t, "a.yaml", model.KindImage, tc.image...)
			got.expectWarnings(t, tc.warnings...)
		})
	}
}

func TestDocumentEndWithACommentEndsTheDocument(t *testing.T) {
	got := extract(t, files{"a.yaml": "a: 1\n... # c\n%YAML 1.2\n---\nimage: node:26.1.0\n"})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expectWarnings(t)
}

func TestGateInAPatchThatIsNotYAMLIsRead(t *testing.T) {
	got := extract(t, files{"a.yaml": "patches:\n  - patch: |\n      [Service]\n      Environment=\"KUBELET_ARGS=--feature-gates=NodeSwap=true\"\n"})
	got.expect(t, "a.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
}

func TestPatchAfterAPropertyOrAnEscapeIsReadAtItsLine(t *testing.T) {
	for name, content := range map[string]string{
		"tag above a block":   "patches:\n  - patch: !!str\n      |-\n      kind: Pod\n\n      image: node:26.1.0\n",
		"anchor and comment":  "patches:\n  - patch: &x # |\n      |\n      kind: Pod\n      image: node:26.1.0\n",
		"tag above a quote":   "patches:\n  - patch: !!str\n\n      'kind: Pod\n\n      image: node:26.1.0'\n",
		"hexadecimal escapes": "patches:\n  - patch: \"# caf\\u00e9 \\xe9 \\U0001F600 \\x20\\n\\\n      kind: Pod\\n\\\n      image: node:26.1.0\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := extract(t, files{"a.yaml": content})
			got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
			got.expectWarnings(t)
		})
	}
}

func TestMergedOperationIsReadOnce(t *testing.T) {
	got := extract(t, files{"a.yaml": "- &x {op: add, path: /a/image, value: node:26.1.0}\n- <<: *x\n"})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
}

func TestImageOfAPatchThatIsNotStaticIsMentioned(t *testing.T) {
	got := extract(t, files{
		"patch.yaml": "- op: replace\n  path: /spec/containers/0/image\n  value: $IMAGE\n- op: replace\n  path: /spec/containers/1/image\n  value: $REGISTRY/node:26.1.0\n" +
			"- op: replace\n  path: /spec/values/image/tag\n  value: 26.2.0\n- op: replace\n  path: /spec/images/0/newTag\n  value: 26.3.0\n",
	})
	got.expect(t, "patch.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expectWarnings(t,
		"unresolved patch.yaml:3 image name is not static: $IMAGE",
		"unresolved patch.yaml:9 image tag without a repository",
		"unresolved patch.yaml:12 image tag without a repository")
}

func TestPatchesInATemplateAreResolved(t *testing.T) {
	const values = "tag: 26.1.0\nref: ghcr.io/acme/app:1.4.0\napiToken: hunter2\n"
	got := extract(t, chartWith(values, `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
spec:
  patches:
    {{- if .Values.web }}
    - patch: |
        - op: replace
          path: /spec/containers/0/image
          value: node:{{ .Values.tag }}
        {{- if .Values.proxy }}
        - op: add
          path: /spec/containers/-
          value: {name: proxy, image: "{{ .Values.registry }}/envoy:v1.31.0"}
        {{- end }}
    {{- end }}
    - patch: |
        kind: Deployment
        spec:
          containers:
            - image: {{ .Values.ref }}
            - image: php:{{ .Values.apiToken }}
            - image: {{ include "image" . }}
    - patch: "[{\"op\": \"replace\", \"path\": \"/spec/image\", \"value\": \"redis:{{ .Values.tag }}\"}]"
    - patch: |
        {{- toYaml .Values.patch | nindent 8 }}
`))
	got.expect(t, template, model.KindImage,
		want{"node:", "node 26.1.0"}, want{"envoy", "envoy v1.31.0"}, want{".Values.ref", "{{ .Values.ref }} 1.4.0"},
		want{"php", "php ?"}, want{"redis", "redis 26.1.0"})
	got.expectWarnings(t, "unresolved "+template+`:22 image name is templated: {{ include "image" . }}`)
	for _, c := range got.components {
		if c.Name == "{{ .Values.ref }}" && (c.Hidden != "ghcr.io/acme/app" || c.Raw != "{{ .Values.ref }}") {
			t.Errorf("got %+v", c)
		}
		if c.Name == "redis" && c.Raw != "redis:{{ .Values.tag }}" {
			t.Errorf("Raw = %q", c.Raw)
		}
		if strings.Contains(c.Raw+c.Version+c.Spec.Reason(), "hunter2") {
			t.Errorf("got %+v", c)
		}
	}
}

func TestPatchInAValuesFileTakesNothingFromTheValuesItOverrides(t *testing.T) {
	got := extract(t, files{
		"values.yaml":      "image: {repository: node, tag: 26.1.0}\n",
		"values-prod.yaml": "patches:\n  - patch: |\n      image: {tag: 1.2.3}\n",
	})
	got.expect(t, "values-prod.yaml", model.KindImage)
	got.expectWarnings(t, "unresolved values-prod.yaml:3 image tag without a repository")
}

func TestPatchInAValuesFileThatIsATemplateIsMentioned(t *testing.T) {
	got := extract(t, files{"values.yaml": "templatePatch: |\n  spec:\n    image: {{ .image }}\n"})
	got.expectWarnings(t, "unresolved values.yaml:3 image in embedded text is not read: image: {{ .image }}")
}

func TestPatchOfAPatchIsRead(t *testing.T) {
	got := extract(t, files{"kustomization.yaml": `patches:
  - patch: |
      - op: add
        path: /spec/patches/-
        value:
          patch: |
            - op: replace
              path: /spec/containers/0/image
              value: node:26.1.0
  - patch: |
      kind: Kustomization
      spec:
        patches:
          - patch: "[{\"op\": \"replace\", \"path\": \"/spec/image\", \"value\": \"php:8.2\"}]"
`})
	got.expect(t, "kustomization.yaml", model.KindImage, want{"node", "node 26.1.0"}, want{"php", "php 8.2"})
	got.expectWarnings(t)
}

func TestPatchThatIsUsedTwiceIsReportedOnce(t *testing.T) {
	got := extract(t, files{"kustomization.yaml": "patches:\n  - patch: &p |\n      image: node:26.1.0\n  - patch: *p\n  - patch: *p\n"})
	got.expect(t, "kustomization.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expectWarnings(t)
}
