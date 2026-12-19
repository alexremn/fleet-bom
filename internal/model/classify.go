// SPDX-License-Identifier: Apache-2.0

package model

import (
	pathpkg "path"
	"slices"
	"strings"
)

// FileType says which extractor owns a path.
type FileType int

const (
	FileNone          FileType = iota
	FileDockerfile             // Dockerfile, Containerfile, Dockerfile[-._]*, *.Dockerfile
	FileWorkflow               // .github/workflows/*.yml|yaml
	FileAction                 // action.yml|yaml in any directory
	FileChart                  // Chart.yaml
	FileValues                 // values.yaml, values[-._]*.yaml, *[-._]values.yaml, values/*.yaml; also .yml
	FileYAML                   // any other .yml|.yaml; *.tpl below a templates directory (Helm partials); Kustomization
	FileTerraform              // *.tf, *.tofu, *.hcl except .terraform.lock.hcl
	FileTerraformVars          // *.tfvars, *.tfvars.json: read as context, never scanned on its own
	FileManifest               // package.json, .nvmrc, .node-version, go.mod, pyproject.toml, .python-version, composer.json, .tool-versions
	FileMeta                   // CODEOWNERS in its three locations, .fleet-bom-ignore at the root
)

// Classify decides by path alone.
func Classify(path string) FileType {
	base := pathpkg.Base(path)
	switch {
	case isWorkflow(path):
		return FileWorkflow
	case isMeta(path):
		return FileMeta
	case isDockerfile(base):
		return FileDockerfile
	}
	switch base {
	case "action.yml", "action.yaml":
		return FileAction
	case "Chart.yaml":
		return FileChart
	case "Kustomization":
		return FileYAML
	case "package.json", ".nvmrc", ".node-version", "go.mod", "pyproject.toml", ".python-version",
		"composer.json", ".tool-versions":
		return FileManifest
	case ".terraform.lock.hcl":
		return FileNone
	}
	switch ext := strings.ToLower(pathpkg.Ext(base)); ext {
	case ".yaml", ".yml":
		if isValues(strings.ToLower(base[:len(base)-len(ext)])) || pathpkg.Base(pathpkg.Dir(path)) == "values" {
			return FileValues
		}
		return FileYAML
	case ".tpl":
		if strings.Contains("/"+pathpkg.Dir(path)+"/", "/templates/") {
			return FileYAML
		}
	case ".tf", ".tofu", ".hcl":
		return FileTerraform
	case ".tfvars":
		return FileTerraformVars
	case ".json":
		if strings.HasSuffix(strings.ToLower(base), ".tfvars.json") {
			return FileTerraformVars
		}
	}
	return FileNone
}

// SkippedDir reports whether path lies in a directory that is never scanned:
// .git, node_modules, vendor, .terraform, .terragrunt-cache. It is also true
// for such a directory itself.
func SkippedDir(path string) bool {
	for dir := range strings.SplitSeq(path, "/") {
		switch dir {
		case ".git", "node_modules", "vendor", ".terraform", ".terragrunt-cache":
			return true
		}
	}
	return false
}

// isWorkflow comes first in Classify: ".github/workflows/dockerfile.yml" is a
// workflow, not a Dockerfile.
func isWorkflow(path string) bool {
	ext := pathpkg.Ext(path)
	return pathpkg.Dir(path) == ".github/workflows" && (ext == ".yml" || ext == ".yaml")
}

func isMeta(path string) bool {
	switch path {
	case ".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS", ".fleet-bom-ignore":
		return true
	}
	return false
}

// sourceExts are the extensions that make a lower-case "dockerfile.go" a source
// or data file about Dockerfiles. "Dockerfile.go" is a Dockerfile for a Go
// service: only the capital letter tells the two apart.
var sourceExts = []string{
	".c", ".cs", ".go", ".html", ".java", ".js", ".json", ".kt", ".php", ".py", ".rb", ".rs", ".scala", ".swift",
	".toml", ".ts", ".tsx", ".txt", ".yaml", ".yml",
}

// dataExts are, with sourceExts, what "dockerfile-lint.sh" may not end in to be
// a Dockerfile.
var dataExts = []string{
	".bash", ".bat", ".cfg", ".conf", ".css", ".csv", ".gradle", ".ini", ".lock", ".log", ".pdf", ".png", ".ps1",
	".rst", ".sh", ".svg", ".xml",
}

func isDockerfile(base string) bool {
	lower := strings.ToLower(base)
	ext := pathpkg.Ext(lower)
	if ext == ".dockerignore" || ext == ".md" {
		return false
	}
	for _, name := range []string{"dockerfile", "containerfile"} {
		if lower == name || strings.HasSuffix(lower, "."+name) {
			return true
		}
		if strings.HasPrefix(lower, name+".") {
			return !strings.HasPrefix(base, name+".") || !slices.Contains(sourceExts, ext)
		}
		if strings.HasPrefix(lower, name+"-") || strings.HasPrefix(lower, name+"_") {
			return !slices.Contains(sourceExts, ext) && !slices.Contains(dataExts, ext)
		}
	}
	return false
}

// isValues tells a Helm values file by its name without the extension.
func isValues(stem string) bool {
	if stem == "values" {
		return true
	}
	for _, separator := range []string{"-", ".", "_"} {
		if strings.HasPrefix(stem, "values"+separator) || strings.HasSuffix(stem, separator+"values") {
			return true
		}
	}
	return false
}
