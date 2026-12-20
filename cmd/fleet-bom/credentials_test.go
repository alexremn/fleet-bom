// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

// Every source below holds the password "hunter2" and, where it can, the query
// "token=hunter3" in an address.
func TestCredentialsInAddressesReachNoOutput(t *testing.T) {
	const u = "https://u:hunter2@h.example.com"
	const q = u + "/charts/x?token=hunter3"
	const image = "u:hunter2@h.example.com/node:26.1.0"
	sources := []struct {
		name, file, content string
		want                string // a component in the CSV report, "" when the source gives only a note or warning
	}{
		{"Chart.yaml repository", "c/Chart.yaml", "name: web\ndependencies: [{name: redis, version: 17.0.0, repository: '" + q + "'}]\n", "helm-chart,redis,17.0.0,https://h.example.com/charts/x"},
		{"Chart.yaml version", "c/Chart.yaml", "name: web\nversion: '" + q + "'\n", "helm-chart,web,"},
		{"Argo CD repoURL", "a.yaml", "apiVersion: argoproj.io/v1alpha1\nkind: Application\nspec: {source: {repoURL: '" + q + "', chart: redis, targetRevision: 17.0.0}}\n", "helm-chart,redis,17.0.0,https://h.example.com/charts/x"},
		{"Argo CD chart and revision", "a.yaml", "apiVersion: argoproj.io/v1alpha1\nkind: Application\nspec: {source: {repoURL: x, chart: '" + u + "/redis?token=hunter3', targetRevision: '" + q + "'}}\n", "helm-chart,redis,https://h.example.com/charts/x"},
		{"Kustomize repo", "kustomization.yaml", "helmCharts: [{name: redis, version: 17.0.0, repo: '" + q + "'}]\n", "helm-chart,redis,17.0.0,https://h.example.com/charts/x"},
		{"helm_release chart", "a.tf", "resource \"helm_release\" \"r\" {\n  chart = \"" + u + "/redis?token=hunter3\"\n}\n", "helm-chart,redis,"},
		{"helm_release reference", "a.tf", "locals {\n  c = \"" + u + "/redis?token=hunter3\"\n}\nresource \"helm_release\" \"r\" {\n  chart = local.c\n  version = \"" + q + "\"\n}\n", "helm-chart,local.c,"},
		{"Terraform image", "a.tf", "module \"m\" {\n  image = \"" + image + "\"\n}\n", "image,node,26.1.0,"},
		{"Terraform note", "a.tf", "resource \"aws_lambda_function\" \"l\" {\n  runtime = \"nodejs-" + u + "-${var.z}\"\n}\n", ""},
		{"Terraform versions", "a.tf", "resource \"aws_db_instance\" \"d\" {\n  engine = \"postgres\"\n  engine_version = \"" + q + "\"\n}\n", "platform,postgres,"},
		{"FROM", "Dockerfile", "FROM " + image + "\n", "image,node,26.1.0,h.example.com/node:26.1.0"},
		{"FROM with a token as the user name", "Dockerfile", "FROM hunter2@h.example.com/node:26.1.0\n", "image,node,26.1.0,h.example.com/node:26.1.0"},
		{"FROM with a token before a short host", "Dockerfile", "FROM hunter2@registry/acme/node:26.1.0\n", "image,node,26.1.0,registry/acme/node:26.1.0"},
		{"FROM with a long token before a short host", "Dockerfile", "FROM " + strings.Repeat("hunter2", 100) + "@registry/node:26.1.0\n", "image,node,26.1.0,registry/node:26.1.0"},
		{"FROM with a slash in the token", "Dockerfile", "FROM hunter2/hunter2@registry/node:26.1.0\n", "image,node,26.1.0,registry/node:26.1.0"},
		{"FROM with a token before a variable", "Dockerfile", "FROM hunter2@$HOST/node:26.1.0\n", "image,node,26.1.0,$HOST/node:26.1.0"},
		{"Terraform image with a token before a variable", "a.tf", "module \"m\" {\n  image = \"hunter2@${var.reg}/node:26.1.0\"\n}\n", "image,node,26.1.0,${var.reg}/node:26.1.0"},
		{"FROM with a token before a short host, not resolved", "Dockerfile", "FROM hunter2@registry/${NOPE}\n", ""},
		{"FROM with a token and only a host", "Dockerfile", "FROM hunter2@ghcr.io\nFROM u:hunter2@ghcr.io\n", ""},
		{"container with a token before a short host", ".github/workflows/a.yml", "jobs:\n  a:\n    container: hunter2@registry/node:26.1.0\n", "image,node,26.1.0,registry/node:26.1.0"},
		{"container with a token and only a host", ".github/workflows/a.yml", "jobs:\n  a:\n    container: hunter2@ghcr.io\n", ""},
		{"uses with a token before a short host", ".github/workflows/a.yml", "jobs:\n  a:\n    steps:\n    - uses: docker://hunter2@registry/node:26.1.0\n", "image,node,26.1.0,docker://registry/node:26.1.0"},
		{"uses with a slash in the token", ".github/workflows/a.yml", "jobs:\n  a:\n    steps:\n    - uses: docker://hunter2/hunter2@registry/node:26.1.0\n", "image,node,26.1.0,docker://registry/node:26.1.0"},
		{"uses with a slash in the token and only a host", ".github/workflows/a.yml", "jobs:\n  a:\n    steps:\n    - uses: docker://hunter2/hunter2@ghcr.io\n", ""},
		{"pod image with a token before a short host", "p.yaml", "apiVersion: v1\nkind: Pod\nspec: {containers: [{image: 'hunter2@registry/node:26.1.0'}, {image: 'hunter2@registry/${X}'}, {image: hunter2@ghcr.io}]}\nx:\n  y: |\n    a: b\n    image: hunter2@registry/node:26\n", ""},
		{"templated image with a token before a short host", "c/templates/a.yaml", "apiVersion: v1\nkind: Pod\nspec:\n  containers:\n  - image: hunter2@registry/node:{{ .Values.tag }}\n  - image: hunter2@registry/{{ .Values.name }}:1\n", ""},
		{"values image with a token before a short host", "values.yaml", "image: {repository: hunter2@registry/node, tag: 26.1.0}\nb: {image: {repository: hunter2@ghcr.io, tag: 26.1.0}}\n", ""},
		{"Terraform image with a token before a short host", "a.tf", "module \"m\" {\n  image = \"hunter2@registry/node:26.1.0\"\n}\nmodule \"n\" {\n  image = \"hunter2@registry/node:${var.z}\"\n}\n", "image,node,26.1.0,registry/node:26.1.0"},
		{"Terraform image with a token and variables", "a.tf", "variable \"v\" {\n  default = \"26.1.0\"\n}\nlocals {\n  i = \"hunter2@registry/node:26.2.0\"\n}\nmodule \"m\" {\n  image = \"hunter2@registry/node:${var.v}\"\n}\nmodule \"n\" {\n  image = local.i\n}\nmodule \"o\" {\n  image = \"hunter2@registry/acme-private:${var.v}\"\n}\n", "image,node,26.1.0,registry/node:${var.v}"},
		{"Argo CD Kustomize image with a token before a short host", "a.yaml", "apiVersion: argoproj.io/v1alpha1\nkind: Application\nspec: {source: {repoURL: x, kustomize: {images: ['php=hunter2@registry/node:26.1.0', 'hunter2@registry/php:8.2']}}}\n", "image,node,26.1.0,"},
		{"Terraform image with a token and only a host", "a.tf", "resource \"aws_lambda_function\" \"l\" {\n  image_uri = \"hunter2@ghcr.io\"\n}\n", ""},
		{"Kustomize repo with only a host", "kustomization.yaml", "helmCharts: [{name: redis, version: 17.0.0, repo: hunter2@c.example.com}]\n", "helm-chart,redis,17.0.0,c.example.com"},
		{"Chart.yaml repository with only a short host", "c/Chart.yaml", "name: web\ndependencies: [{name: redis, version: 17.0.0, repository: 'u:hunter2@registry'}]\n", "helm-chart,redis,17.0.0,registry"},
		{"chart with a token before a short host", "a.yaml", "apiVersion: argoproj.io/v1alpha1\nkind: Application\nspec: {sources: [{repoURL: x, chart: hunter2@registry/redis-17.0.0.tgz}, {repoURL: x, chart: hunter2@ghcr.io}, {repoURL: x, chart: 'hunter2@registry/${X}'}]}\n", "helm-chart,redis,17.0.0,"},
		{"helm_release with a token before a short host", "a.tf", "resource \"helm_release\" \"r\" {\n  chart = \"hunter2@registry/redis\"\n}\nresource \"helm_release\" \"s\" {\n  chart = \"hunter2@registry/${var.z}\"\n}\n", "helm-chart,redis,,registry/redis"},
		{"FROM with a digest", "Dockerfile", "FROM u:hunter2@h.example.com/node:26.1.0@sha256:" + strings.Repeat("0a", 32) + "\n", "image,node,26.1.0,h.example.com/node:26.1.0@sha256:0a0a"},
		{"FROM that is not resolved", "Dockerfile", "FROM " + q + "\nFROM " + u + "/${NOPE}\n", ""},
		{"COPY --from", "Dockerfile", "FROM scratch\nCOPY --from=" + image + " /a /b\n", "image,node,26.1.0,"},
		{"apk add", "Dockerfile", "FROM scratch\nRUN apk add nodejs=" + u + "\n", "runtime,node,"},
		{"unknown instruction", "Dockerfile", "FROM scratch\nFETCH " + q + "\n" + q + " x\n", ""},
		{"container", ".github/workflows/a.yml", "jobs:\n  a:\n    container: " + image + "\n", "image,node,26.1.0,"},
		{"uses", ".github/workflows/a.yml", "jobs:\n  a:\n    steps:\n    - uses: docker://" + image + "\n", "image,node,26.1.0,docker://h.example.com/node:26.1.0"},
		{"setup-node", ".github/workflows/a.yml", "jobs:\n  a:\n    steps:\n    - uses: actions/setup-node@v6\n      with: {node-version: '" + q + "'}\n", "runtime,node,https://h.example.com/charts/x"},
		{"package.json", "package.json", `{"engines": {"node": "` + q + `"}}`, "runtime,node,https://h.example.com/charts/x"},
		{"broken package.json", "package.json", `{"engines": {"node": ` + q + `}}`, ""},
		{".nvmrc", ".nvmrc", q + "\n", "runtime,node,https://h.example.com/charts/x"},
		{".tool-versions", ".tool-versions", "nodejs ref:" + q + "\n", "runtime,node,ref:https://h.example.com/charts/x"},
		{"go.mod", "go.mod", "module x\ngo " + u + "\n", ""},
		{"pyproject.toml", "pyproject.toml", "[project]\nrequires-python = \"" + u + "\"\nx = " + u + "\n", ""},
		{"composer.json", "composer.json", `{"require": {"php": "` + q + `"}}`, "runtime,php,https://h.example.com/charts/x"},
		{"image note", "p.yaml", "apiVersion: v1\nkind: Pod\nspec: {containers: [{image: '" + u + "/${X}'}]}\nx:\n  y: |\n    a: b\n    image: " + u + "/node:26\n", ""},
		{"apiVersion", "p.yaml", "apiVersion: " + u + "/v1\nkind: Pod\n", ""},
		{"values tag", "values.yaml", "image: {repository: node, tag: '" + q + "'}\n", ""},
		{"templated chart", "c/templates/a.yaml", "a: {{ if }}\nimage: {{ .x }} " + u + "/node:26\n", ""},
		{"broken YAML", "p.yaml", "image: node:26.1.0\n  x: [" + u + "\n- *" + u + "\n", "image,node,26.1.0,"},
		{"eksctl", "e.yaml", "apiVersion: eksctl.io/v1alpha5\nkind: ClusterConfig\nmetadata: {version: '" + q + "'}\n", "platform,eks,"},
		{"text of file()", "a.tf", "resource \"helm_release\" \"r\" {\n  chart = file(\"s.txt\")\n}\nmodule \"m\" {\n  image = file(\"s.txt\")\n}\n", ""},
		{"template", "site.yaml", "{% if x %}\nimage: " + u + "/node:26\n{% endif %}\nrepository: '" + q + "'\n", ""},
		{"feature gate", "p.yaml", "args: ['--feature-gates=Abc=" + u + "']\n", ""},
		{"long password", "a.yaml", "helmCharts: [{name: redis, version: 1.0.0, repo: 'https://u:" + strings.Repeat("hunter2", 2000) + "@h.example.com/x'}]\n", "helm-chart,redis,1.0.0,"},
	}
	for _, s := range sources {
		files := map[string]string{s.file: s.content}
		if strings.HasPrefix(s.file, "c/templates/") {
			files["c/Chart.yaml"] = "name: web\n"
		}
		files["s.txt"] = q // for file()
		dir := repoDir(t, "app", files)
		for _, format := range []string{"human", "json", "markdown", "csv", "sarif", "github"} {
			res := invoke(t, "query", "*", "-o", format, dir)

			if out := res.stdout + res.stderr; strings.Contains(strings.ToLower(out), "hunter") {
				t.Errorf("%s as %s shows a credential:\n%s", s.name, format, out)
			}
			if format == "csv" && !strings.Contains(res.stdout, ","+s.want) {
				t.Errorf("%s: no %q in\n%s%s", s.name, s.want, res.stdout, res.stderr)
			}
		}
	}
}
