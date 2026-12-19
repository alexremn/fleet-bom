// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"slices"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestImagesInYAMLOfAnyToolAreRead(t *testing.T) {
	got := extract(t, files{
		"envs/prod.yaml": "replicas: 2\nimage:\n  repository: node\n  tag: 26.3.0\n",
		"helmfile.yaml": `environments: {prod: {}}
releases:
  - name: web
    namespace: {{ .Environment.Name }}
    values:
      - image: {repository: ghcr.io/acme/node, tag: 26.2.0}
        sidecar:
          image:
            repository: php
            tag: {{ requiredEnv "TAG" }}
`,
		"docker-compose.yml": `services:
  web:
    image: node:26.1.0
  db:
    image: "postgres:${PG:-15}"
  built: {build: .}
`,
		".gitlab-ci.yml":       "default:\n  image: node:26.1.0\ntest:\n  image: {name: 'php:8.2', entrypoint: ['']}\n",
		".circleci/config.yml": "jobs:\n  build:\n    docker:\n      - image: cimg/node:26.1.0\n",
		"stack.yaml":           "Resources:\n  Task:\n    Image: node:26.1.0\n",
	})
	got.expect(t, "envs/prod.yaml", model.KindImage, want{"tag", "node 26.3.0"})
	got.expect(t, "helmfile.yaml", model.KindImage, want{"26.2.0", "node 26.2.0"}, want{"TAG", "php ?"})
	got.expect(t, "docker-compose.yml", model.KindImage, want{"node", "node 26.1.0"}, want{"postgres", "postgres ?"})
	got.expect(t, ".gitlab-ci.yml", model.KindImage, want{"node", "node 26.1.0"}, want{"php", "php 8.2"})
	got.expect(t, ".circleci/config.yml", model.KindImage, want{"cimg", "node 26.1.0"})
	got.expect(t, "stack.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expectWarnings(t)
	for _, c := range got.components {
		if c.Source != model.SourceYAML {
			t.Errorf("source %s, want yaml: %+v", c.Source, c)
		}
	}
}

func TestValuesOfAnyNameInsideAChartAreHelm(t *testing.T) {
	c := extract(t, files{
		"c/Chart.yaml":     "name: web\n",
		"c/envs/prod.yaml": "image: {repository: node, tag: 26.3.0}\n",
	}).only(t, model.KindImage)
	if c.Source != model.SourceHelm || c.Version != "26.3.0" {
		t.Errorf("got %+v", c)
	}
}

func TestYAMLWithoutKubernetesOrImagesIsNotRead(t *testing.T) {
	got := extract(t, files{
		"openapi.yaml": "info: {title: x}\ndescription: an image of the repository\na: [",
		"broken.yaml":  "a: [",
	})
	if len(got.components)+len(got.warnings) != 0 {
		t.Errorf("got %+v %+v", got.components, got.warnings)
	}
}

func TestBrokenYAMLOfAnyToolMakesTheScanIncompleteAndIsReadLineByLine(t *testing.T) {
	got := extract(t, files{"site.yaml": "web:\n  image: node:26.1.0\n   oops: [\n---\nnothing here: [\n"})
	got.expect(t, "site.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expectWarnings(t, "parse-error site.yaml:3 invalid YAML, read line by line: ", "parse-error site.yaml:5 invalid YAML, ")

	for name, content := range (files{
		"a value on the next line":        "services:\n  web:\n    image:\n      node:26.1.0\n   ports: [a\n",
		"a format string is no template":  "check:\n  image: docker:28\n  script:\n    - docker inspect -f '{{.State.Status}}' web\n   - echo\n",
		"a format after a string":         "check:\n  image: docker:28\n  script:\n    - docker inspect \"a\" {{.Id}}\n   - echo\n",
		"an expression in a closed value": "check:\n  image: docker:28\n  a: {b: \"{{.x}} {{.y}}\"}\n   - echo\n",
		"a list of lists":                 "check:\n  image: docker:28\n  a:\n    [[1, 2], [3]]\n   - echo\n",
		"a condition of bash":             "check:\n  image: docker:28\n  script: |\n    [[ -f x ]]\n   oops: [\n",
		"shell expansions":                "check:\n  image: docker:28\n  script:\n    - echo ${#a[@]} ${a%%.*} %{http_code}\n   - echo\n",
		"an expression of Azure DevOps":   "container:\n  image: ${{ parameters.image }}\n   oops: [\n",
		"an annotation is no placeholder": "image: node:26.1.0\nowner: me@example.com, you@example.com\n oops: [\n",
	}) {
		got := extract(t, files{"ci.yml": content})
		if !slices.ContainsFunc(got.warnings, model.Warning.Incomplete) {
			t.Errorf("%s: got %+v", name, got.warnings)
		}
	}
}

func TestYAMLWhoseDataLooksLikeATemplateIsComplete(t *testing.T) {
	got := extract(t, files{"ci.yml": "check:\n  image: docker:28\n  script:\n    - docker ps --format x{{\"\\n  a\\n\"}}\n"})
	got.expect(t, "ci.yml", model.KindImage, want{"docker:28", "docker 28"})
	if slices.ContainsFunc(got.warnings, model.Warning.Incomplete) {
		t.Errorf("got %+v", got.warnings)
	}
}

func TestTemplateThatIsNotYAMLIsANoteAndReadLineByLine(t *testing.T) {
	for name, content := range (files{
		"Go template":                "{{- if .web }}\nweb:\n  image: node:26.1.0\n{{- else }}\n web: [\n{{- end }}\n",
		"Go template, value":         "web:\n  image: node:26.1.0\n  namespace: {{ .ns }}\nx not found in {{ .ns }}\n",
		"Jinja":                      "{% if web %}\nweb:\n  image: node:26.1.0\n{% endif %}\n",
		"Jinja in a list":            "web:\n  image: node:26.1.0\n  ports:\n  {%- for p in ports %}\n  - {{ p }}\n  {%- endfor %}\n",
		"Jinja expression":           "web:\n  image: node:26.1.0\n  name: {{ names['web'] }}\n",
		"Jinja comment":              "{# the web #}\nweb:\n  image: node:26.1.0\n",
		"ERB":                        "web:\n  image: node:26.1.0\n<% if db %>\ndb: {}\n<% end %>\n",
		"templatefile()":             "web:\n  image: node:26.1.0\n%{ if db ~}\ndb: {}\n%{ endif ~}\n",
		"templatefile() block":       "web:\n  image: node:26.1.0\n${indent(2, db)}\n",
		"placeholders with @":        "web:\n  image: node:26.1.0\n  name: @NAME@\n",
		"placeholders with %":        "web:\n  image: node:26.1.0\n  name: %NAME%\n",
		"expression after a string":  "web:\n  image: node:26.1.0\n  env: \"a\" {{ extra }}\n",
		"expression after a mapping": "web:\n  image: node:26.1.0\n  data: {a: \"b\", c: [1]} {{ extra }}\n",
		"expression after a list":    "web:\n  image: node:26.1.0\n  - ['a'] {{ extra }}\n",
		"Template Toolkit":           "web:\n  image: node:26.1.0\n[% IF db %]\ndb: {}\n[% END %]\n",
		"Go template with [[ and ]]": "web:\n  image: node:26.1.0\n[[- if .db ]]\n db: [\n[[- end ]]\n",
		"manifest with Jinja":        "apiVersion: v1\nkind: Pod\n{% if web %}\nspec: {containers: [{image: 'node:26.1.0'}]}\n{% endif %}\n",
	}) {
		got := extract(t, files{"web.yaml": content})
		if c := got.only(t, model.KindImage); c.Name != "node" || c.Version != "26.1.0" {
			t.Errorf("%s: got %+v", name, c)
		}
		if len(got.warnings) != 1 || got.warnings[0].Code != model.NoteFallback {
			t.Errorf("%s: got %+v", name, got.warnings)
		}
	}
}

func TestValuesThatAreNotImageReferencesGiveNothing(t *testing.T) {
	got := extract(t, files{"site.yaml": `a: {image: https://cdn.example.com/logo.png}
b: {image: "https://cdn.example.com/${NAME}"}
c: {image: logo.png}
d: {image: "${NAME}.svg"}
e: {image: /static/hero}
f: {image: ./hero}
g: {image: A picture of a node}
h: {image: "It costs $5: a {{count}} picture"}
i: {heroImage: "https://example.com:8080/a"}
j: {repository: https://github.com/nodejs/node}
k: {repository: git@github.com:nodejs/node.git}
l: {repository: nodejs/node}
m: {repo: nodejs/node}
n: {repo: https://github.com/nodejs/node, tag: v26.1.0}
o: {tag: v26.1.0}
p: |
  image: https://example.com/a.png
  image: a picture of a node
  image: logo.png
`})
	if len(got.components)+len(got.warnings) != 0 {
		t.Errorf("got %+v %+v", got.components, got.warnings)
	}
}

func TestKustomizeImagesTakeTheNewNameAndTag(t *testing.T) {
	got := extract(t, files{
		"overlays/prod/kustomization.yaml": `resources: [../../base]
images:
  - name: web
    newName: ghcr.io/acme/node
    newTag: 26.3.0
  - name: php
    newTag: "8.2"
  - name: redis
    digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
  - name: envoy
`,
		"flux.yaml": "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nspec:\n  images:\n    - {name: python, newTag: 3.12.1}\n",
	})
	got.expect(t, "overlays/prod/kustomization.yaml", model.KindImage,
		want{"26.3.0", "node 26.3.0"}, want{"8.2", "php 8.2"}, want{"sha256", "redis ?"})
	got.expect(t, "flux.yaml", model.KindImage, want{"python", "python 3.12.1"})
	got.expectWarnings(t)
}

func TestKustomizeImageWithOnlyANewNameHasAnUnknownVersion(t *testing.T) {
	got := extract(t, files{"prod/Kustomization": "images:\n  - name: web\n    newName: ghcr.io/acme/node\n  - name: php\n"})
	got.expect(t, "prod/Kustomization", model.KindImage, want{"newName", "node ?"})
	got.expectWarnings(t)
	if c := got.only(t, model.KindImage); c.Spec.Reason() != "newName only: the tag stays the one set where the image is used" {
		t.Errorf("got %+v", c)
	}
}

func TestFileNamedKustomizationIsRead(t *testing.T) {
	got := extract(t, files{"prod/Kustomization": "images:\n  - name: web\n    newName: node\n    newTag: 26.3.0\n"})
	got.expect(t, "prod/Kustomization", model.KindImage, want{"26.3.0", "node 26.3.0"})
}

func TestRepoNextToATagIsARepository(t *testing.T) {
	got := extract(t, files{"envs/prod.yaml": `web:
  repo: ghcr.io/acme/node
  tag: 26.3.0
job:
  image: {repo: php, tag: ""}
`})
	got.expect(t, "envs/prod.yaml", model.KindImage, want{"26.3.0", "node 26.3.0"}, want{"php", "php ?"})
	got.expectWarnings(t)
}

func TestEksctlClusterVersionIsThePlatform(t *testing.T) {
	got := extract(t, files{
		"cluster.yaml": "apiVersion: eksctl.io/v1alpha5\nkind: ClusterConfig\nmetadata:\n  name: prod\n  version: \"1.31\"\n",
		"other.yaml":   "apiVersion: example.com/v1\nkind: ClusterConfig\nmetadata: {name: prod, version: \"1.31\"}\n",
		"default.yaml": "apiVersion: eksctl.io/v1alpha5\nkind: ClusterConfig\nmetadata:\n  name: dev\n",
	})
	got.expect(t, "cluster.yaml", model.KindPlatform, want{"1.31", "eks 1.31"})
	got.expect(t, "other.yaml", model.KindPlatform)
	got.expect(t, "default.yaml", model.KindPlatform, want{"dev", "eks ?"})
}
