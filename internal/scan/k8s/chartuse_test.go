// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestChartsThatArgoCDFluxAndKustomizeInstall(t *testing.T) {
	got := extract(t, files{
		"argo.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Application
spec:
  source:
    repoURL: https://charts.example.com/stable
    chart: redis
    targetRevision: 17.0.0
---
apiVersion: argoproj.io/v1alpha1
kind: ApplicationSet
spec:
  template:
    spec:
      sources:
        - {repoURL: registry.example.com, chart: charts/Kafka, targetRevision: 26.x}
        - {repoURL: https://charts.example.com, chart: mysql}
        - {repoURL: https://github.com/acme/deploy, targetRevision: v1.2.3, path: apps}
`,
		"flux.yaml": `apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
spec:
  chart:
    spec:
      chart: ./charts/podinfo
      version: ">=6.0.0 <7.0.0"
      sourceRef: {kind: GitRepository, name: podinfo}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
spec:
  chart: {spec: {chart: nginx}}
`,
		"kustomization.yaml": `helmCharts:
  - name: minecraft
    repo: https://charts.example.com/games
    version: 3.1.3
  - name: local
`,
	})
	got.expect(t, "argo.yaml", model.KindChart, want{"17.0.0", "redis 17.0.0"}, want{"Kafka", "kafka 26.x"}, want{"mysql", "mysql ?"})
	got.expect(t, "flux.yaml", model.KindChart, want{">=6.0.0", "podinfo >=6.0.0 <7.0.0"}, want{"nginx", "nginx ?"})
	got.expect(t, "kustomization.yaml", model.KindChart, want{"3.1.3", "minecraft 3.1.3"}, want{"local", "local ?"})
	got.expectWarnings(t)
	for _, c := range got.components {
		if c.Name == "redis" && c.Raw != "https://charts.example.com/stable" {
			t.Errorf("Raw = %q", c.Raw)
		}
	}
}

func TestTemplatedChartVersionIsUnknownAndATemplatedChartIsANote(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":  "name: web\n",
		"c/values.yaml": "redis: 17.0.0\npassword: hunter2\n",
		"c/templates/apps.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Application
spec:
  sources:
    - {repoURL: oci, chart: redis, targetRevision: "{{ .Values.redis }}"}
    - {repoURL: oci, chart: kafka, targetRevision: "{{ .Values.password }}"}
    - {repoURL: oci, chart: "{{ .Values.password }}", targetRevision: 1.0.0}
`,
		"flux.yaml": "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nspec: {chart: {spec: {chart: nginx, version: \"${NGINX}\"}}}\n",
	})
	got.expect(t, "c/templates/apps.yaml", model.KindChart, want{".redis", "redis 17.0.0"}, want{"kafka", "kafka ?"})
	got.expect(t, "flux.yaml", model.KindChart, want{"nginx", "nginx ?"})
	got.expectWarnings(t, "unresolved c/templates/apps.yaml:7 chart name is not static: {{ .Values.password }}")
}

func TestKeysNamedChartThatInstallNothing(t *testing.T) {
	got := extract(t, files{
		"values.yaml": "chart: redis\nversion: 1.0.0\ndashboard: {chart: {spec: line}, version: 2.0.0}\nrepo: {}\n",
		"pod.yaml":    "apiVersion: v1\nkind: Pod\nmetadata: {labels: {chart: web-1.0.0}}\n",
	})
	got.expect(t, "values.yaml", model.KindChart)
	got.expect(t, "pod.yaml", model.KindChart)
}

func TestImagesThatArgoCDGivesToKustomize(t *testing.T) {
	got := extract(t, files{"app.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Application
spec:
  source:
    path: overlays/prod
    kustomize:
      images:
        - web=ghcr.io/acme/node:26.1.0
        - php:8.2-fpm
        - cache=redis
        - ruby@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`})
	got.expect(t, "app.yaml", model.KindImage, want{"web=", "node 26.1.0"}, want{"php", "php 8.2-fpm"},
		want{"cache=", "redis ?"}, want{"ruby", "ruby ?"})
	got.expectWarnings(t)
}

func TestPackagedChartGivesNameAndVersion(t *testing.T) {
	got := extract(t, files{"argo.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Application
spec:
  sources:
    - {repoURL: oci, chart: ./redis-17.0.0.tgz}
    - {repoURL: oci, chart: "./", targetRevision: 1.0.0}
`})
	got.expect(t, "argo.yaml", model.KindChart, want{"redis-17", "redis 17.0.0"})
	got.expectWarnings(t)
}

// As in "kustomize edit set image", an asterisk keeps the current value.
func TestAsteriskInAnImageOfArgoCDKeepsTheCurrentValue(t *testing.T) {
	got := extract(t, files{"app.yaml": `apiVersion: argoproj.io/v1alpha1
kind: Application
spec:
  source:
    kustomize:
      images:
        - node=*:26.3.0
        - ghcr.io/acme/php=*:8.2@*
        - web=ruby:*
        - python=*@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
        - redis=*:*
        - "*:1.0.0"
`})
	got.expect(t, "app.yaml", model.KindImage, want{"node=", "node 26.3.0"}, want{"php=", "php 8.2"}, want{"web=", "ruby ?"}, want{"python=", "python ?"})
	got.expectWarnings(t, "unresolved app.yaml:12 image name is not static: ")
}

func TestArgoCDSourceInPlainYAMLIsRead(t *testing.T) {
	got := extract(t, files{"apps.yaml": "source:\n  repoURL: https://charts.example.com\n  chart: redis\n  targetRevision: 17.0.0\n"})
	got.expect(t, "apps.yaml", model.KindChart, want{"17.0.0", "redis 17.0.0"})
}
