// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// maxVersions bounds how many versions of the generated code are read.
const maxVersions = 20

// generated reads the Terraform code that a Terragrunt file writes next to the
// module, as a module of its own. With a "%{ if }" there are several versions of
// the code, which are read until each side was in one of them.
func (x *extraction) generated(f file) {
	contents := x.generatedContents(f.body)
	isRead := map[*hclsyntax.TemplateExpr]bool{}
	for range maxVersions {
		if x.generatedModule(f, contents, isRead) {
			return
		}
	}
	for _, content := range contents {
		if !isRead[content] {
			x.note(content.SrcRange, "generated code not read completely: too many conditions")
		}
	}
}

// generatedContents returns the texts of all generated files that are Terraform code.
func (x *extraction) generatedContents(body *hclsyntax.Body) []*hclsyntax.TemplateExpr {
	var found []*hclsyntax.TemplateExpr
	for _, block := range body.Blocks {
		if block.Type == "generate" {
			found = append(found, x.generatedContent(settingsOf(block.Body))...)
		}
	}
	attr := body.Attributes["generate"]
	if attr == nil || isNull(attr.Expr) {
		return found
	}
	for _, s := range x.generatedSettings(attr.Expr, "") {
		for _, name := range s.names {
			for _, s := range x.generatedSettings(s.entries[name].expr, s.entries[name].why) {
				found = append(found, x.generatedContent(s.settings(""))...)
			}
		}
	}
	return found
}

// generatedSettings returns the object an expression stands for, if any; what
// is missing in it is a note.
func (x *extraction) generatedSettings(expr hclsyntax.Expression, why string) []*object {
	if isNull(expr) {
		return nil
	}
	o, reason := x.object(expr)
	if o != nil {
		reason = o.open
	}
	if reason = cmp.Or(reason, why); reason != "" {
		x.note(expr.Range(), "generate not resolved completely: "+reason)
	}
	if o == nil {
		return nil
	}
	return []*object{o}
}

func (x *extraction) generatedContent(s settings) []*hclsyntax.TemplateExpr {
	contents, ok := s["contents"]
	if !ok {
		return nil
	}
	if name, ok := s["path"]; ok && !isTerraformCode(x.versionOf(name).value) {
		return nil
	}
	var found []*hclsyntax.TemplateExpr
	exprs, complete := x.alternatives(contents.expr)
	for _, expr := range exprs {
		if template, ok := expr.(*hclsyntax.TemplateExpr); ok {
			found = append(found, template)
		} else if !isNull(expr) {
			x.note(contents.expr.Range(), "generated code not read: "+cmp.Or(x.reduce(expr).why, describe(expr)))
		}
	}
	if !complete {
		x.note(contents.expr.Range(), "generated code not read completely: too many alternatives")
	}
	return found
}

// isTerraformCode reports whether a path is, or can be, that of a .tf or .tofu file.
func isTerraformCode(name string) bool {
	if at := strings.LastIndex(name, unresolved); at >= 0 {
		if name = name[at+len(unresolved):]; !strings.Contains(name, ".") {
			return true
		}
	}
	ext := path.Ext(name)
	return strings.EqualFold(ext, ".tf") || strings.EqualFold(ext, ".tofu")
}

// generatedModule reads the files that a Terragrunt file generates, with one
// side of every "%{ if }", if possible one that is not in isRead. It adds what
// it has read completely, and reports whether that is everything.
func (x *extraction) generatedModule(f file, contents []*hclsyntax.TemplateExpr, isRead map[*hclsyntax.TemplateExpr]bool) (isAll bool) {
	isAll = true
	var files []file
	codes := map[string]*generatedCode{}
	for i, content := range contents {
		g := &generatedCode{x: x, isRead: isRead, name: fmt.Sprintf("%s#%d.tf", f.path, i)} // next to f
		body, problem := g.parse(content)
		maps.Copy(isRead, g.nowRead)
		isAll = isAll && isRead[content]
		if problem != nil {
			problem.File = f.path
			problem.Line = cmp.Or(problem.Line, content.SrcRange.Start.Line)
			x.warnings = append(x.warnings, *problem)
			continue
		}
		files = append(files, file{path: g.name, src: g.shown.Bytes(), body: body})
		codes[g.name] = g
		for _, text := range g.filledIn {
			x.readAsCode[text] = true
		}
	}
	if len(files) == 0 {
		return isAll
	}
	u := newUnit(files, nil, x.outside, x.budget)
	u.src[f.path] = f.src
	sub := u.extraction(u.sets[0])
	sub.isGenerated = true
	for _, inner := range files {
		codes[inner.path].bind(sub.resolver, inner.body)
	}
	sub.all()
	x.adopt(sub, f.path, codes)
	return isAll
}

// adopt takes over what was found in generated code, at the lines of the file
// name that writes it.
func (x *extraction) adopt(sub *extraction, name string, codes map[string]*generatedCode) {
	for _, c := range sub.components {
		if g := codes[c.File]; g != nil {
			c.File, c.Line = name, g.line(c.Line)
		}
		c.Source = x.source
		if key := keyOf(c); !x.seen[key] {
			x.seen[key] = true
			x.components = append(x.components, c)
		}
	}
	for _, w := range sub.warnings {
		if g := codes[w.File]; g != nil {
			w.File, w.Line = name, g.line(w.Line)
		}
		x.warnings = append(x.warnings, w)
	}
	if codes[x.outside.shared.full] != nil {
		x.outside.shared.full = name
	}
}
