// SPDX-License-Identifier: Apache-2.0

// Package hcl extracts components from Terraform and Terragrunt files.
package hcl

import (
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/model"
)

// Extract implements model.Extractor. The .tf and .tofu files of a directory
// are one module; every .hcl file stands alone.
func Extract(repo *model.Repo) ([]model.Component, []model.Warning) {
	modules := map[string][]string{}
	var dirs, standalone, varFiles []string
	for _, name := range repo.Files {
		switch model.Classify(name) {
		case model.FileTerraform:
			if strings.EqualFold(path.Ext(name), ".hcl") {
				standalone = append(standalone, name)
				continue
			}
			dir := path.Dir(name)
			if modules[dir] == nil {
				dirs = append(dirs, dir)
			}
			modules[dir] = append(modules[dir], name)
		case model.FileTerraformVars:
			varFiles = append(varFiles, name)
		}
	}
	variables := map[string][]string{} // by module directory
	for _, name := range varFiles {
		if dir, ok := moduleAbove(modules, path.Dir(name)); ok {
			variables[dir] = append(variables[dir], name)
		}
	}

	var out output
	inserted := newShared(repo.Read)
	for _, dir := range dirs {
		if inserted.isCrowded {
			break
		}
		left := maxModuleBytes
		files := out.parseAll(repo, dir, modules[dir], &left)
		varFiles := out.parseAll(repo, dir, variables[dir], &left)
		out.extractUnit(files, varFiles, newOutside(inserted, left))
	}
	for _, name := range standalone {
		if inserted.isCrowded {
			break
		}
		left := maxModuleBytes
		files := out.parseAll(repo, path.Dir(name), []string{name}, &left)
		out.extractUnit(files, nil, newOutside(inserted, left))
	}
	if inserted.full != "" {
		out.warnings = append(out.warnings, model.Warning{
			Code: model.WarnTooLarge, File: inserted.full,
			Message: fmt.Sprintf("file() and templatefile() insert more than %d MiB in this repository; from here on they are not read", maxInserted>>20),
		})
	}
	return model.SortComponents(out.components), model.SortWarnings(out.warnings)
}

// moduleAbove returns the nearest directory with .tf files, from dir upwards.
func moduleAbove(modules map[string][]string, dir string) (string, bool) {
	for modules[dir] == nil {
		if dir == "." || dir == "/" {
			return "", false
		}
		dir = path.Dir(dir)
	}
	return dir, true
}

// output collects the results of every unit.
type output struct {
	components []model.Component
	warnings   []model.Warning
}

// file is one parsed file.
type file struct {
	path string
	src  []byte
	body *hclsyntax.Body
}

// parseAll reads the files in order. A file that cannot be read or parsed
// becomes a warning and is left out; so is one that is larger than what is
// left of the bytes of its module directory dir.
func (out *output) parseAll(repo *model.Repo, dir string, paths []string, left *int) []file {
	var files []file
	for _, name := range paths {
		src, err := repo.Read(name)
		if err != nil {
			out.warnings = append(out.warnings, model.ReadWarning(name, err))
			continue
		}
		if len(src) > *left {
			out.warnings = append(out.warnings, model.Warning{
				Code: model.WarnTooLarge, File: name,
				Message: fmt.Sprintf("not read: more than %d MiB of HCL in directory %s", maxModuleBytes>>20, quote(dir)),
			})
			continue
		}
		*left -= len(src)
		src = bytes.TrimPrefix(src, []byte("\ufeff"))
		body, line, problem := parse(src, name)
		if problem != "" {
			if model.Classify(name) == model.FileTerraformVars { // the detail can quote a secret
				problem, _, _ = strings.Cut(problem, ": ")
			}
			out.warnings = append(out.warnings, model.Warning{
				Code: model.WarnParse, File: name, Line: line, Message: clean(problem),
			})
			continue
		}
		files = append(files, file{path: name, src: src, body: body})
	}
	return files
}

func parse(src []byte, name string) (body *hclsyntax.Body, line int, problem string) {
	if strings.EqualFold(path.Ext(name), ".json") {
		return parseJSON(src, name)
	}
	tokens, _ := hclsyntax.LexConfig(src, name, hcl.InitialPos)
	if line, problem := tooComplex(tokens); line > 0 {
		return nil, line, problem
	}
	parsed, diags := hclsyntax.ParseConfig(src, name, hcl.InitialPos)
	if diags.HasErrors() {
		line, problem = firstError(diags)
		return nil, line, problem
	}
	body, ok := parsed.Body.(*hclsyntax.Body)
	if !ok {
		return nil, 0, "not HCL native syntax"
	}
	return body, 0, ""
}

func firstError(diags hcl.Diagnostics) (line int, problem string) {
	for _, d := range diags {
		if d.Severity == hcl.DiagError {
			if d.Subject != nil {
				line = d.Subject.Start.Line
			}
			return line, d.Summary + ": " + d.Detail
		}
	}
	return 0, ""
}

// extractUnit reads the files with the automatic variable set. For every other
// set it reads only the blocks whose values the set can change.
func (out *output) extractUnit(files, varFiles []file, inserted *outside) {
	if len(files) == 0 {
		return
	}
	budget := maxWork
	u := newUnit(files, varFiles, inserted, &budget)
	for i, set := range u.sets {
		x := u.extraction(set)
		if i == 0 {
			x.all()
		} else {
			x.affected(u.dependencies())
		}
		x.source = model.SourceTerraform
		for _, expr := range set.fromFiles {
			x.gatesIn(expr)
		}
		out.components = append(out.components, x.components...)
		out.warnings = append(out.warnings, x.warnings...)
		if inserted.isCrowded {
			out.warnings = append(out.warnings, model.Warning{
				Code: model.WarnTooLarge, File: files[0].path,
				Message: fmt.Sprintf("more than %d components and notes; the rest of the Terraform files of the repository is not read", model.MaxComponents),
			})
			break
		}
		if budget <= 0 {
			out.warnings = append(out.warnings, model.Warning{
				Code: model.WarnParse, File: files[0].path, Message: "expressions are too large to evaluate completely",
			})
			break
		}
	}
	if budget > 0 && inserted.nestedWork <= 0 {
		out.warnings = append(out.warnings, model.Warning{
			Code: model.WarnParse, File: files[0].path, Message: "objects are too large to find every cluster version in them",
		})
	}
	if inserted.full {
		out.warnings = append(out.warnings, model.Warning{
			Code: model.WarnTooLarge, File: files[0].path,
			Message: fmt.Sprintf("directory %s has more than %d MiB of HCL with the templates it inserts; one was read as plain text",
				quote(path.Dir(files[0].path)), maxModuleBytes>>20),
		})
	}
}

func sourceOf(f file) string {
	_, hasInputs := f.body.Attributes["inputs"]
	base := path.Base(f.path)
	if base == "terragrunt.hcl" || base == "terragrunt.stack.hcl" || hasInputs && isStandalone(f) {
		return model.SourceTerragrunt
	}
	return model.SourceTerraform
}

func isStandalone(f file) bool { return strings.EqualFold(path.Ext(f.path), ".hcl") }

// attributesOf returns the attributes of a body in source order.
func attributesOf(body *hclsyntax.Body) []*hclsyntax.Attribute {
	attrs := make([]*hclsyntax.Attribute, 0, len(body.Attributes))
	for _, attr := range body.Attributes {
		attrs = append(attrs, attr)
	}
	slices.SortFunc(attrs, func(a, b *hclsyntax.Attribute) int { return a.SrcRange.Start.Byte - b.SrcRange.Start.Byte })
	return attrs
}
