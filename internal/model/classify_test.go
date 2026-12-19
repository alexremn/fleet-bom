// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestClassifyByPath(t *testing.T) {
	for want, paths := range map[model.FileType][]string{
		model.FileDockerfile: {
			"Dockerfile", "a/b/Dockerfile", "dockerfile", "DOCKERFILE", "Containerfile", "Dockerfile.prod", "Containerfile.ci",
			"api.Dockerfile", "api.dockerfile", "api.containerfile",
			// a capital letter: the Dockerfile of a Go, Python or JavaScript service
			"Dockerfile.go", "Dockerfile.py", "Containerfile.js", "dockerfile.prod", "dockerfile.alpine",
		},
		model.FileWorkflow: {
			".github/workflows/ci.yml", ".github/workflows/ci.yaml",
			// a workflow whatever else its name looks like
			".github/workflows/dockerfile.yml", ".github/workflows/action.yml", ".github/workflows/values.yaml",
		},
		model.FileAction:    {"action.yml", "action.yaml", ".github/actions/setup/action.yml", "values/action.yml"},
		model.FileChart:     {"Chart.yaml", "deploy/chart/Chart.yaml", "charts/values/Chart.yaml"},
		model.FileTerraform: {"main.tf", "live/prod/terragrunt.hcl", "root.hcl"},
		model.FileTerraformVars: {
			"terraform.tfvars", "env/prod.tfvars", "x.auto.tfvars",
		},
		model.FileValues: {
			"values.yaml", "chart/values.yaml", "values-prod.yaml", "values.prod.yaml", "prod-values.yaml", "prod.values.yaml",
			// helm reads -f values-prod.yml as well
			"values.yml", "values-prod.yml",
			"values_prod.yaml", "prod_values.yml", "values/prod.yaml", "deploy/values/eu/values/x.yml",
		},
		model.FileYAML: {
			"Kustomization", "prod/Kustomization", "k8s/app.yaml", "k8s/app.yml", "a.YAML", "sub/.github/workflows/ci.yml", ".github/workflows/sub/ci.yml",
			"dockerfile.yaml", ".github/dependabot.yml", "chart.yaml", "myvalues.yaml", "valuesprod.yaml", "values/eu/prod.yaml", "myvalues/a.yaml", "chart/templates/deployment.yaml",
			// Helm partials hold containers and their images
			"chart/templates/_helpers.tpl", "templates/_pod.tpl", "chart/templates/web/_pod.TPL", "chart/templates/values.yaml.tpl",
		},
		model.FileManifest: {
			"package.json", "web/package.json", ".nvmrc", ".node-version", "go.mod", "pyproject.toml", ".python-version",
			"composer.json", ".tool-versions",
		},
		model.FileMeta: {"CODEOWNERS", ".github/CODEOWNERS", "docs/CODEOWNERS", ".fleet-bom-ignore"},
		model.FileNone: {
			"", "README.md", "main.go", ".terraform.lock.hcl", "infra/.terraform.lock.hcl", "Dockerfile.dockerignore",
			"build/Dockerfile.dockerignore", "api.Dockerfile.dockerignore", ".dockerignore", "values.yaml.tpl",
			"chart/_helpers.tpl", "scripts/user_data.tpl", "mytemplates/a.tpl", "templates", "templates.tpl", "chart/templates/NOTES.txt",
			"sub/CODEOWNERS", "sub/.fleet-bom-ignore", "package-lock.json", "go.sum", "main.tf.json", "Dockerfiles/readme",
			"mydockerfile", "kustomization", "Kustomization.md", "nvmrc",
			// source code and documentation about Dockerfiles
			"internal/scan/dockerfile.go", "dockerfile.py", "containerfile.ts", "dockerfile.json", "Dockerfile.md", "dockerfile.md",
		},
	} {
		for _, p := range paths {
			if got := model.Classify(p); got != want {
				t.Errorf("Classify(%q) = %d, want %d", p, got, want)
			}
		}
	}
}

func TestDockerfileWithADashOrUnderscore(t *testing.T) {
	for p, want := range map[string]model.FileType{
		"Dockerfile-dev": model.FileDockerfile, "Dockerfile_prod": model.FileDockerfile, "Containerfile-x": model.FileDockerfile,
		"dockerfile-dev": model.FileDockerfile, "a/containerfile_ci": model.FileDockerfile,
		"Dockerfile-node-26.1": model.FileDockerfile, "Dockerfile-dev.prod": model.FileDockerfile,
		"dockerfile-maven-plugin.xml": model.FileNone, "dockerfile_test.go": model.FileNone, "dockerfile-lint.sh": model.FileNone,
		"Dockerfile-notes.md": model.FileNone, "Dockerfile-dev.dockerignore": model.FileNone, "dockerfile-parser.json": model.FileNone,
		"dockerfiles": model.FileNone, "dockerfile-build.yaml": model.FileYAML,
		".github/workflows/dockerfile-lint.yml": model.FileWorkflow,
	} {
		if got := model.Classify(p); got != want {
			t.Errorf("Classify(%q) = %d, want %d", p, got, want)
		}
	}
}

func TestOpenTofuAndJSONVariables(t *testing.T) {
	for p, want := range map[string]model.FileType{
		"main.tofu": model.FileTerraform, "infra/eks.tofu": model.FileTerraform,
		"terraform.tfvars.json": model.FileTerraformVars, "env/prod.auto.tfvars.json": model.FileTerraformVars,
		"tfvars.json": model.FileNone, "main.tf.json": model.FileNone,
	} {
		if got := model.Classify(p); got != want {
			t.Errorf("Classify(%q) = %d, want %d", p, got, want)
		}
	}
}

func TestSkippedDirectories(t *testing.T) {
	for _, p := range []string{
		".git/config", "node_modules/x/package.json", "web/node_modules/x/package.json", "vendor/a/go.mod",
		"infra/.terraform/modules/eks/main.tf", "live/.terragrunt-cache/x/main.tf", "web/node_modules", "vendor",
	} {
		if !model.SkippedDir(p) {
			t.Errorf("%q must be skipped", p)
		}
	}
	for _, p := range []string{"", "a/b.tf", ".github/workflows/ci.yml", "vendors/go.mod", "chart/charts/redis/values.yaml", ".gitignore"} {
		if model.SkippedDir(p) {
			t.Errorf("%q must not be skipped", p)
		}
	}
}
