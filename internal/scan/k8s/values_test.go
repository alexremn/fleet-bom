// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

const chartYAML = `apiVersion: v2
name: Web-App
version: 1.4.0
appVersion: "3.8.2"
dependencies:
  - name: redis
    version: ~20.1
    repository: https://charts.example.com/stable
  - name: common
    repository: file://../common
`

func TestChartAndItsDependencies(t *testing.T) {
	got := extract(t, files{"c/Chart.yaml": chartYAML})
	got.expect(t, "c/Chart.yaml", model.KindChart,
		want{"version: 1.4.0", "web-app 1.4.0"}, want{"~20.1", "redis ~20.1"}, want{"name: common", "common ?"})
	got.expect(t, "c/Chart.yaml", model.KindAPI)
	for _, c := range got.components {
		if c.Name == "redis" && c.Raw != "https://charts.example.com/stable" {
			t.Errorf("Raw = %q", c.Raw)
		}
	}
}

func TestBrokenChartFileIsReported(t *testing.T) {
	extract(t, files{"c/Chart.yaml": "name: [\n"}).expectWarnings(t, "parse-error c/Chart.yaml:")
}

func TestImageShapesOfAValuesFile(t *testing.T) {
	got := extract(t, files{"values.yaml": `image:
  repository: ghcr.io/acme/web
  tag: 1.2.3
mirrored:
  image: {registry: quay.io, repository: acme/node, tag: "26.1.0"}
pinned:
  repository: php
  tag: "8.2"
  digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
digestOnly:
  repository: ruby
  digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
controller:
  image: ingress-nginx/controller
  tag: v1.12.0
a:
  b:
    sidecar: {image: envoyproxy/envoy:v1.31.0}
elastic:
  image: docker.elastic.co/kibana/kibana
  imageTag: 8.5.1
float:
  repository: golang
  tag: 1.20
`})
	got.expect(t, "values.yaml", model.KindImage,
		want{"tag: 1.2.3", "web 1.2.3"}, want{"quay.io", "node 26.1.0"}, want{`tag: "8.2"`, "php 8.2"},
		want{"repository: ruby", "ruby ?"}, want{"tag: v1.12.0", "controller v1.12.0"}, want{"envoy:", "envoy v1.31.0"},
		want{"imageTag", "kibana 8.5.1"}, want{"tag: 1.20", "go 1.20"})
	for _, c := range got.components {
		if c.Name == "node" && (c.Qualified != "quay.io/acme/node" || c.Raw != "quay.io/acme/node:26.1.0") {
			t.Errorf("got %+v", c)
		}
	}
}

func TestEmptyTagIsTheAppVersionOfTheChart(t *testing.T) {
	const values = "image:\n  repository: ghcr.io/acme/web\n  tag: \"\"\n"
	c := extract(t, files{"c/Chart.yaml": "name: web\nappVersion: \"3.8.2\"\n", "c/values.yaml": values}).only(t, model.KindImage)
	if c.Version != "3.8.2" || !c.Spec.Exact() || c.Via != "empty tag: Chart.yaml appVersion" || c.Line != 3 || c.Raw != "ghcr.io/acme/web" {
		t.Errorf("got %+v", c)
	}
	c = extract(t, files{"c/Chart.yaml": "name: web\n", "c/values.yaml": values}).only(t, model.KindImage)
	if c.Spec.Known() || c.Version != "" || c.Via != "" {
		t.Errorf("without appVersion: got %+v", c)
	}
	c = extract(t, files{"c/Chart.yaml": "name: web\nappVersion: 3.8.2\n", "c/values-prod.yaml": values}).only(t, model.KindImage)
	if c.Spec.Known() {
		t.Errorf("an override file does not decide about appVersion: got %+v", c)
	}
}

func TestOverrideWithOnlyATagTakesTheRepositoryFromValues(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":  "name: web\n",
		"c/values.yaml": "image: &i\n  registry: quay.io\n  repository: acme/node\n  tag: 24.1.0\njob:\n  image: php\n  tag: 8.3.1\nalias:\n  image: *i\n",
		"c/values-prod.yaml": `image:
  tag: 26.1.0
job:
  tag: 8.2.0
unrelated:
  tag: blue
gone:
  image: {tag: 1.0.0}
gone2:
  reloaderImage: {tag: 1.0.0}
alias:
  image:
    tag: 26.2.0
`,
		"c/env/stage-values.yaml": "image:\n  tag: 26.3.0\n",
	})
	got.expect(t, "c/values-prod.yaml", model.KindImage,
		want{"26.1.0", "node 26.1.0"}, want{"8.2.0", "php 8.2.0"}, want{"26.2.0", "node 26.2.0"})
	got.expect(t, "c/env/stage-values.yaml", model.KindImage, want{"26.3.0", "node 26.3.0"})
	got.expectWarnings(t,
		"unresolved c/values-prod.yaml:8 image tag without a repository",
		"unresolved c/values-prod.yaml:10 image tag without a repository")
	for _, c := range got.components {
		if c.File == "c/values-prod.yaml" && c.Name == "node" && (c.Via != "repository from values.yaml" || c.Qualified != "quay.io/acme/node") {
			t.Errorf("got %+v", c)
		}
	}
}

func TestTagOfASubchartIsMentionedInTheParentValues(t *testing.T) {
	got := extract(t, files{
		"c/values.yaml": "postgresql:\n  image:\n    tag: 15.4.0\n",
		"release.yaml":  "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nspec:\n  values:\n    image: {tag: 26.1.0}\n",
	})
	got.expectWarnings(t,
		"unresolved c/values.yaml:3 image tag without a repository",
		"unresolved release.yaml:5 image tag without a repository")
}

func TestImageBehindAnUnresolvedRegistryRepeatsTheValuesOnlyWithTheSamePath(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":  "name: web\n",
		"c/values.yaml": "image: quay.io/acme/app:1.4.0\n",
		"c/templates/a.yaml": "image: {{ .Release.Name }}/acme/app:1.4.0\nweb: {image: \"{{ .Release.Name }}/other/app:1.4.0\"}\n" +
			"last: {image: \"{{ .Release.Name }}/app:1.4.0\"}\n",
	})

	var names []string
	for _, c := range got.components {
		if c.Kind == model.KindImage {
			names = append(names, fmt.Sprintf("%s %s %v", c.File, c.Qualified, c.Partial))
		}
	}
	if want := "c/templates/a.yaml other/app true, c/values.yaml quay.io/acme/app false"; strings.Join(names, ", ") != want {
		t.Errorf("got %v, want %s", names, want)
	}
}

func TestTemplatedValueInAValuesFile(t *testing.T) {
	got := extract(t, files{"c/values.yaml": `image: "{{ .Values.registry }}/node:26.1.0"
web: {repository: php, tag: "{{ .Chart.AppVersion }}"}
gone: {image: "{{ .Values.x }}"}
`})
	got.expect(t, "c/values.yaml", model.KindImage, want{"node", "node 26.1.0"}, want{"php", "php ?"})
	got.expectWarnings(t, "unresolved c/values.yaml:3 image name is not static: {{ .Values.x }}")
}

func TestBrokenValuesFileIsReportedAndReadLineByLine(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":       "name: web\nappVersion: 3.8.2\n",
		"c/values.yaml":      "image:\n  repository: node\n  tag: 26.1.0\nother: node:24\n oops: [\n",
		"c/templates/a.yaml": "image: \"php:{{ .Values.missing | default \"8.3\" }}\"\n",
	})
	got.expect(t, "c/values.yaml", model.KindImage, want{"repository: node", "node ?"})
	got.expect(t, "c/templates/a.yaml", model.KindImage, want{"php", "php ?"})
	if len(got.warnings) != 1 || got.warnings[0].Code != model.WarnParse {
		t.Errorf("got %+v", got.warnings)
	}
}

func TestVersionNextToARepositoryIsItsTag(t *testing.T) {
	c := extract(t, files{
		"c/Chart.yaml":  "name: web\nappVersion: 3.8.2\n",
		"c/values.yaml": "job:\n  repository: node\n  version: 26.1.0\n",
	}).only(t, model.KindImage)
	if c.Name != "node" || c.Version != "26.1.0" || c.Line != 3 {
		t.Errorf("got %+v", c)
	}
}

func TestFileInAValuesDirectoryOverridesTheChart(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":       "name: web\n",
		"c/values.yaml":      "image: {repository: node, tag: 24.1.0}\n",
		"c/values/prod.yaml": "image:\n  tag: 26.1.0\n",
	})
	got.expect(t, "c/values/prod.yaml", model.KindImage, want{"26.1.0", "node 26.1.0"})
}

func TestOverrideNextToACompleteReferenceIsNotItsTag(t *testing.T) {
	got := extract(t, files{
		"c/values.yaml":      "job:\n  image: node:24.1.0\n  version: 3\n",
		"c/values-prod.yaml": "job:\n  version: 4\n",
	})
	got.expect(t, "c/values.yaml", model.KindImage, want{"node", "node 24.1.0"})
	got.expect(t, "c/values-prod.yaml", model.KindImage)
	got.expectWarnings(t)
}

func TestMissingTagIsNotTheAppVersion(t *testing.T) {
	c := extract(t, files{
		"c/Chart.yaml":  "name: web\nappVersion: 3.8.2\n",
		"c/values.yaml": "image:\n  repository: ghcr.io/acme/web\n",
	}).only(t, model.KindImage)
	if c.Spec.Known() || c.Version != "" || c.Via != "" || c.Line != 2 || c.Spec.Reason() != "no tag in values.yaml" {
		t.Errorf("got %+v", c)
	}
}

func TestEmptyTagOfALanguageRuntimeIsNotTheAppVersion(t *testing.T) {
	for _, name := range []string{"node", "bitnami/python", "php", "golang", "library/java", "ruby", "eclipse-temurin"} {
		c := extract(t, files{
			"c/Chart.yaml":  "name: web\nappVersion: 3.8.2\n",
			"c/values.yaml": "job:\n  repository: " + name + "\n  tag: \"\"\n",
		}).only(t, model.KindImage)
		if c.Spec.Known() || c.Version != "" || c.Via != "" || c.Line != 3 {
			t.Errorf("%s: got %+v", name, c)
		}
	}
}

func TestVersionInTheImageNameStaysWhenTheTagIsMissing(t *testing.T) {
	c := extract(t, files{
		"c/Chart.yaml":  "name: web\nappVersion: 3.8.2\n",
		"c/values.yaml": "job: {repository: gcr.io/distroless/nodejs22-debian12}\n",
	}).only(t, model.KindImage)
	if c.Name != "node" || c.Version != "22" || !c.Spec.Known() {
		t.Errorf("got %+v", c)
	}
}

func TestBrokenValuesFileWithBracesIsAParseError(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":  "name: {{ x }}: [\n",
		"c/values.yaml": "host: \"{{ .Release.Name }}\"\nimage:\n  tag: 26.1.0\n oops: [\n",
	})
	got.expectWarnings(t, "parse-error c/Chart.yaml:", "parse-error c/values.yaml:")
}

func TestImageNameNextToATagIsAnImage(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml": "name: web\n",
		"c/values.yaml": `web:
  imageName: node
  imageTag: 26.3.0
job: {imageName: ghcr.io/acme/php, tag: "8.2"}
old: {image_name: ruby, image_tag: 3.1.0}
whole: {imageName: "redis:7.2", imageTag: 6.0.1}
empty: {imageName: python, imageTag: ""}
hero: {imageName: hero}
photo: {imageName: A picture of a node, tag: holiday}
`,
		"c/values-prod.yaml":   "web:\n  imageTag: 26.1.0\n",
		"c/templates/pod.yaml": "image: \"{{ .Values.web.imageName }}:{{ .Values.web.imageTag }}\"\n",
	})
	got.expect(t, "c/values.yaml", model.KindImage, want{"imageTag: 26.3.0", "node 26.3.0"}, want{"php", "php 8.2"},
		want{"ruby", "ruby 3.1.0"}, want{"redis", "redis 7.2"}, want{"python", "python ?"})
	got.expect(t, "c/values-prod.yaml", model.KindImage, want{"26.1.0", "node 26.1.0"})
	got.expect(t, "c/templates/pod.yaml", model.KindImage)
	got.expectWarnings(t)
}

func TestAWholeImageUnderImageNameIsReadInAnyCase(t *testing.T) {
	for _, key := range []string{"imageName", "ImageName", "imagename", "ImageRepository"} {
		got := extract(t, files{"a.yaml": key + ": node:26.1.0\n"})
		got.expect(t, "a.yaml", model.KindImage, want{"node:26.1.0", "node 26.1.0"})
	}
}

func TestEveryNameOfAnImageRepositoryNextToAnImageTagIsRead(t *testing.T) {
	for _, keys := range [][2]string{
		{"imageRepository", "imageTag"}, {"image_repository", "image_tag"}, {"imageRepo", "imageTag"}, {"image_repo", "image_tag"},
	} {
		got := extract(t, files{
			"c/Chart.yaml":       "name: web\n",
			"c/values.yaml":      "web:\n  " + keys[0] + ": ghcr.io/acme/node\n  " + keys[1] + ": 26.3.0\nwhole: {" + keys[0] + ": 'redis:7.2', " + keys[1] + ": 6.0.1}\nalone: {" + keys[0] + ": acme/web}\n",
			"c/values-prod.yaml": "web:\n  " + keys[1] + ": 26.1.0\n",
		})
		got.expect(t, "c/values.yaml", model.KindImage, want{"26.3.0", "node 26.3.0"}, want{"whole:", "redis 7.2"})
		got.expect(t, "c/values-prod.yaml", model.KindImage, want{"26.1.0", "node 26.1.0"})
		got.expectWarnings(t)
	}
}
