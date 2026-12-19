// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestEveryContainerListOfAWorkloadIsRead(t *testing.T) {
	const podSpec = `
      initContainers:
        - name: init
          image: busybox:1.36
      containers:
        - name: app
          image: "ghcr.io/acme/node:26.1.0-alpine"
        - name: proxy
          image: 'envoyproxy/envoy:v1.31.0' # sidecar
      ephemeralContainers:
        - name: debug
          image: php:8.2
`
	for kind, head := range map[string]string{
		"Deployment":  "apiVersion: apps/v1\nkind: Deployment\nspec:\n  template:\n    spec:",
		"DaemonSet":   "apiVersion: apps/v1\nkind: DaemonSet\nspec:\n  template:\n    spec:",
		"StatefulSet": "apiVersion: apps/v1\nkind: StatefulSet\nspec:\n  template:\n    spec:",
		"CronJob":     "apiVersion: batch/v1\nkind: CronJob\nspec:\n  jobTemplate: {}\n  x:\n   y:\n    spec:",
		"Pod":         "apiVersion: v1\nkind: Pod\nspec:",
		"Rollout":     "apiVersion: argoproj.io/v1alpha1\nkind: Rollout\nspec:\n  template:\n    spec:",
	} {
		t.Run(kind, func(t *testing.T) {
			got := extract(t, files{"app.yaml": head + podSpec})
			got.expect(t, "app.yaml", model.KindImage,
				want{"busybox", "busybox 1.36"},
				want{"acme/node", "node 26.1.0-alpine"},
				want{"envoyproxy", "envoy v1.31.0"},
				want{"php", "php 8.2"})
			got.expectWarnings(t)
		})
	}
}

func TestImageWithoutATagHasAnUnknownVersion(t *testing.T) {
	c := extract(t, files{"a.yaml": "apiVersion: v1\nkind: Pod\nspec: {containers: [{image: node}]}"}).only(t, model.KindImage)
	if c.Spec.Known() || c.Spec.Reason() != "no tag (defaults to latest)" || c.Raw != "node" {
		t.Errorf("got %+v", c)
	}
}

func TestValueThatIsNotAnImageIsIgnored(t *testing.T) {
	got := extract(t, files{"crd.yaml": `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
properties:
  image: {type: string, description: the image}
  other: {image: "", tag: "", repository: ""}
  text: {image: not an image}
  number: {image: 26}
  empty: {image: }
`})
	got.expect(t, "crd.yaml", model.KindImage)
	got.expectWarnings(t)
}

func TestSubstitutionInTheTagGivesAnUnknownVersion(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
spec:
  containers:
    - image: node:${NODE_TAG:=24}
    - image: ${REGISTRY}/php:8.2
    - image: $(REGISTRY)/python:3.12
    - image: ${IMAGE}
    - image: $IMAGE
`})
	got.expect(t, "a.yaml", model.KindImage,
		want{"NODE_TAG", "node ?"}, want{"php", "php 8.2"}, want{"python", "python 3.12"})
	got.expectWarnings(t,
		"unresolved a.yaml:8 image name is not static: ${IMAGE}",
		"unresolved a.yaml:9 image name is not static: $IMAGE")
}

func TestDataOfAConfigMapHoldsNoImages(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
data:
  image: node:26.1.0
  nested: {repository: node, tag: "26"}
kind: ConfigMap
---
apiVersion: v1
kind: Secret
stringData: {image: node:26.1.0}
data: {image: node:26.1.0}
binaryData: {image: node:26.1.0}
`})
	got.expect(t, "a.yaml", model.KindImage)
}

func TestOtherImageShapes(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: example.com/v1
kind: App
spec:
  full: {registry: quay.io/, repository: acme/node, tag: 26.1.0}
  pinned:
    repository: php
    tag: "8.2"
    digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
  controller:
    registry: registry.k8s.io
    image: ingress-nginx/controller
    tag: v1.12.0
  untagged:
    repository: redis
  both:
    repository: ghcr.io/acme/web
    image: acme/worker
    tag: 1.2.3
  named:
    image: {name: python, tag: "3.12"}
  volume:
    image: {reference: "quay.io/acme/model:v7"}
  reloaderImage: golang:1.26.3
  imageName: ghcr.io/cloudnative-pg/postgresql:16.4
  Image: ruby:3.3
  backgroundImage: img/logo.png
  dependency: {repository: "https://charts.example.com/stable", version: 1.2.3}
`})
	got.expect(t, "a.yaml", model.KindImage,
		want{"full:", "node 26.1.0"},
		want{`tag: "8.2"`, "php 8.2"},
		want{"tag: v1.12.0", "controller v1.12.0"},
		want{"repository: redis", "redis ?"},
		want{"tag: 1.2.3", "web 1.2.3"},
		want{"tag: 1.2.3", "worker 1.2.3"},
		want{"python", "python 3.12"},
		want{"acme/model", "model v7"},
		want{"reloaderImage", "go 1.26.3"},
		want{"cloudnative-pg", "postgresql 16.4"},
		want{"Image: ruby", "ruby 3.3"},
	)
}

func TestAPIVersionAndKindAreOneComponent(t *testing.T) {
	got := extract(t, files{"a.yaml": `# comment
kind: PodDisruptionBudget
apiVersion: policy/v1beta1
---
apiVersion: v1
kind: List
items:
  - apiVersion: batch/v1beta1
    kind: CronJob
  - apiVersion: v1 # second
    kind: Service
---
apiVersion: apps/v1
kind: Deployment
spec:
  ownerReferences: [{apiVersion: foo/v1, kind: Foo}]
`})
	got.expect(t, "a.yaml", model.KindAPI,
		want{"policy/v1beta1", "policy/v1beta1/PodDisruptionBudget"},
		want{"apiVersion: v1\nkind: List", "v1/List"},
		want{"batch/v1beta1", "batch/v1beta1/CronJob"},
		want{"# second", "v1/Service"},
		want{"apps/v1", "apps/v1/Deployment"})
	if c := got.components[0]; c.Raw != "policy/v1beta1" {
		t.Errorf("Raw = %q", c.Raw)
	}
}

func TestBrokenDocumentDoesNotHideTheOthers(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
spec: {containers: [{image: node:26.1.0}]}
--- # broken
kind: Job
apiVersion: batch/v1
spec:
  image: php:8.2
   command: [oops
  args:
    - --feature-gates
    - NodeSwap=true
---
apiVersion: v1
kind: Service
spec: {image: redis:7.2}
`})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"}, want{"php", "php 8.2"}, want{"redis", "redis 7.2"})
	got.expect(t, "a.yaml", model.KindAPI,
		want{"apiVersion: v1\nkind: Pod", "v1/Pod"}, want{"batch/v1", "batch/v1/Job"}, want{"apiVersion: v1\nkind: Service", "v1/Service"})
	got.expect(t, "a.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
	if len(got.warnings) != 1 || got.warnings[0].Code != model.WarnParse || got.warnings[0].Line < 4 || got.warnings[0].Line > 13 {
		t.Errorf("want one parse-error inside the broken document, got %+v", got.warnings)
	}
}

func TestUnreadableImageLineOfABrokenDocumentIsMentioned(t *testing.T) {
	got := extract(t, files{"a.yaml": "apiVersion: v1\nkind: Pod\nspec:\n  image: \"node:26.1.0\n"})
	got.expectWarnings(t, "parse-error a.yaml:", "unresolved a.yaml:4 ")
}

func TestBrokenConfigMapHoldsNoImages(t *testing.T) {
	got := extract(t, files{"a.yaml": "apiVersion: v1\nkind: ConfigMap\ndata:\n  image: node:26.1.0\n x: [\n"})
	got.expect(t, "a.yaml", model.KindImage)
	got.expect(t, "a.yaml", model.KindAPI, want{"apiVersion", "v1/ConfigMap"})
}

func TestDocumentMarkersDoNotHideContent(t *testing.T) {
	got := extract(t, files{"a.yaml": "%YAML 1.1\r\n---\r\napiVersion: v1\r\nkind: Pod\r\nimage: node:26.1.0\r\n...\r\n# next\r\nimage: php:8.2\r\n--- {image: 'redis:7.2'}\r\n"})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"}, want{"php", "php 8.2"}, want{"redis", "redis 7.2"})
	got.expectWarnings(t)
}

func TestLinesAreExactAfterUnicodeLineBreaks(t *testing.T) {
	got := extract(t, files{"a.yaml": "\ufeffapiVersion: v1\nkind: Pod # a\u2028\nimage: node:26.1.0\n"})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
}

func TestAliasesAndMergeKeysAreFollowed(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
x-base: &base
  repository: acme/node
  tag: "24.1.0"
x-ref: &ref php:8.2
one:
  <<: *base
  tag: "26.1.0"
two:
  <<: [{other: 1}, *base]
  tag: "26.2.0"
three:
  image: *ref
`})
	got.expect(t, "a.yaml", model.KindImage,
		want{"24.1.0", "node 24.1.0"}, want{"26.1.0", "node 26.1.0"}, want{"26.2.0", "node 26.2.0"}, want{"&ref", "php 8.2"})
}

func TestAliasBombAndSelfReferenceEndWithAWarning(t *testing.T) {
	bomb := "apiVersion: v1\nkind: Pod\nimage: node:26.1.0\na: &a {x: 1}\n"
	for c := 'b'; c <= 'z'; c++ {
		bomb += fmt.Sprintf("%c: &%c [%s]\n", c, c, strings.Repeat(fmt.Sprintf("*%c, ", c-1), 10))
	}
	for name, content := range map[string]string{
		"bomb":  bomb,
		"self":  "apiVersion: v1\nkind: Pod\nimage: node:26.1.0\na: &a {b: *a}\n",
		"merge": "apiVersion: v1\nkind: Pod\nimage: node:26.1.0\na: &a {<<: *a, c: [*a, *a]}\n",
		"deep":  "apiVersion: v1\nkind: Pod\nimage: node:26.1.0\na: " + strings.Repeat("[", 500) + strings.Repeat("]", 500) + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := extract(t, files{"a.yaml": content})
			got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
			got.expectWarnings(t, "parse-error a.yaml:1 document too large or too deeply aliased")
		})
	}
}

func TestManifestInsideAnotherObjectIsReported(t *testing.T) {
	got := extract(t, files{
		"values.yaml": `extraObjects:
  - apiVersion: policy/v1beta1
    kind: PodDisruptionBudget
    metadata: {name: x}
`,
		"object.yaml": `apiVersion: kubernetes.crossplane.io/v1
kind: Object
metadata: {name: o}
spec:
  manifest:
    apiVersion: batch/v1beta1
    kind: CronJob
    metadata: {name: c}
  scaleTargetRef: {apiVersion: apps/v1beta1, kind: Deployment, name: x}
`,
	})
	got.expect(t, "values.yaml", model.KindAPI, want{"policy", "policy/v1beta1/PodDisruptionBudget"})
	got.expect(t, "object.yaml", model.KindAPI,
		want{"crossplane", "kubernetes.crossplane.io/v1/Object"}, want{"batch", "batch/v1beta1/CronJob"})
}

func TestImageInEmbeddedTextIsMentioned(t *testing.T) {
	got := extract(t, files{"app.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Application
spec:
  helm:
    values: |
      replicas: 1
      image: node:26.1.0
  patches:
    - patch: |-
        - name: x
          image: php:8.2
  list:
    - |
      image: redis:7.2
  note: |
    The image: is chosen later.
---
apiVersion: v1
kind: ConfigMap
data:
  x: |
    image: node:26.1.0
`})
	got.expect(t, "app.yaml", model.KindImage)
	got.expectWarnings(t,
		"unresolved app.yaml:7 image in embedded text is not read: image: node:26.1.0",
		"unresolved app.yaml:11 image in embedded text is not read: image: php:8.2",
		"unresolved app.yaml:14 image in embedded text is not read: image: redis:7.2")
}

func TestImageWithACustomTagIsRead(t *testing.T) {
	got := extract(t, files{"a.yaml": "apiVersion: v1\nkind: Pod\nimage: !Sub node:26.1.0\n"})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
}
