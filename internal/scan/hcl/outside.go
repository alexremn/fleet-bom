// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"bytes"
	"path"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/alexremn/fleet-bom/internal/model"
)

// shared holds the files that the modules of a repository insert with file()
// and templatefile().
type shared struct {
	read  func(string) ([]byte, error)
	files map[string][]byte // nil when it cannot be read
	done  map[string]bool   // plain files that were read for a purpose: every module finds the same
	left  int               // bytes that can still be inserted
	room  int               // components and notes that can still be reported
	full  string            // the first file with a call that was left out

	isCrowded bool // room ran out
}

func newShared(read func(string) ([]byte, error)) *shared {
	return &shared{read: read, files: map[string][]byte{}, done: map[string]bool{}, left: maxInserted, room: model.MaxComponents}
}

// load returns the content of a file for one use, nil when there is none.
func (s *shared) load(name, user string) []byte {
	content, known := s.files[name]
	if s.full == "" && !known {
		var err error
		if content, err = s.read(name); err != nil {
			content = nil
		} else if content == nil {
			content = []byte{}
		}
		content = bytes.TrimPrefix(content, []byte("\ufeff"))
	}
	s.left -= max(len(content), minInserted)
	if s.left < 0 {
		if s.full == "" {
			s.full = user
		}
		return nil
	}
	s.files[name] = content
	return content
}

// outside is what one module inserts.
type outside struct {
	*shared
	names  map[string]bool // files whose text is never shown
	parsed map[template]hclsyntax.Expression
	left   int  // bytes of templates that can still be parsed
	full   bool // a template was read as plain text

	nestedWork int // what is left to spend on nested versions, see maxWork
}

// template is one use of a file: every call has its own variables.
type template struct {
	call *hclsyntax.FunctionCallExpr
	file string
}

func newOutside(s *shared, left int) *outside {
	return &outside{shared: s, names: map[string]bool{}, parsed: map[template]hclsyntax.Expression{}, left: left, nestedWork: maxWork}
}

func readsFile(e *hclsyntax.FunctionCallExpr) bool {
	return len(e.Args) > 0 && (e.Name == "file" || e.Name == "filebase64" || e.Name == "templatefile")
}

// insert returns the text of the file a call reads, as a template with its own
// file name and lines; nil with a reason, or nil when it was already read for
// the same purpose. Only container definitions and user data may call it: a
// file can hold a secret, so no other expression ever sees its text, and what
// is found in it goes through vetted.
func (r *resolver) insert(e *hclsyntax.FunctionCallExpr, purpose string) (expr hclsyntax.Expression, why string) {
	name, shown, ok := r.filePath(e)
	if !ok || r.src[name] != nil {
		return nil, describe(e)
	}
	if isHidden(name) {
		return nil, "file " + shown + " is hidden or in an excluded directory"
	}
	isTemplate := e.Name == "templatefile"
	if !isTemplate && r.outside.done[purpose+name] {
		return nil, ""
	}
	content := r.outside.load(name, e.NameRange.Filename)
	if content == nil {
		return nil, "file " + shown + " cannot be read"
	}
	r.outside.names[name] = true
	if !isTemplate {
		r.outside.done[purpose+name] = true
	}
	expr = r.outside.parsed[template{e, name}]
	if expr == nil {
		if expr = r.parseInserted(content, name, isTemplate); expr == nil {
			return nil, "file " + shown + " is too large"
		}
		r.outside.parsed[template{e, name}] = expr
	}
	if isTemplate && len(e.Args) > 1 {
		r.bind(expr, e.Args[1])
	}
	return expr, ""
}

func (r *resolver) parseInserted(content []byte, name string, isTemplate bool) hclsyntax.Expression {
	cost := 1 + len(content)/4
	if isTemplate { // parsed once per call
		cost += minTemplateCost
		if isTemplate = len(content) <= r.outside.left; isTemplate {
			r.outside.left -= len(content)
		} else {
			r.outside.full = true
		}
	}
	if !r.spend(cost) {
		return nil
	}
	return parseText(content, name, isTemplate)
}

// isHidden reports whether a path must not be read, whatever the ignore files
// say: ".git", ".env" and the like hold credentials. Some file systems ignore
// case; "\\" and "~" are for Windows, which also has short names ("GIT~1").
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.Contains(name, "/.") || strings.ContainsAny(name, `\~`) ||
		model.SkippedDir(strings.ToLower(name))
}

// filePath evaluates the path of a file inside the repository. It knows
// path.module, and takes a relative path as one from the module directory.
// shown is the path as it may appear in a message.
func (r *resolver) filePath(e *hclsyntax.FunctionCallExpr) (name, shown string, ok bool) {
	arg, isTemplate := r.reduce(e.Args[0]).expr.(*hclsyntax.TemplateExpr)
	if !isTemplate {
		return "", "", false
	}
	isReferenced := hclsyntax.Expression(arg) != e.Args[0]
	var b strings.Builder
	for _, part := range arg.Parts {
		if ref, isRef := part.(*hclsyntax.ScopeTraversalExpr); isRef && render(ref.Traversal) == "path.module" {
			b.WriteString(".")
			continue
		}
		t := r.partText(part)
		isReferenced = isReferenced || t.isReferenced()
		b.WriteString(t.value)
	}
	given := b.String()
	if given == "" || len(given) > maxPath || given[0] == '/' || strings.Contains(given, unresolved) {
		return "", "", false
	}
	name = path.Join(path.Dir(e.NameRange.Filename), given)
	shown = quote(name)
	if isReferenced {
		shown = "named by " + references(arg)
		if hclsyntax.Expression(arg) != e.Args[0] {
			shown = "named by " + references(e.Args[0])
		}
	}
	return name, shown, name != ".." && !strings.HasPrefix(name, "../")
}

const (
	// maxPath is longer than any path a file system accepts.
	maxPath = 4096
	// minTemplateCost makes small templates that insert each other use up the budget.
	minTemplateCost = 5000
)

// parseText makes an expression of the content of a file. A template that
// does not parse is taken as plain text, so that nothing in it is lost.
func parseText(content []byte, name string, isTemplate bool) hclsyntax.Expression {
	if isTemplate {
		tokens, _ := hclsyntax.LexTemplate(content, name, hcl.InitialPos)
		if line, _ := tooComplex(tokens); line == 0 {
			expr, diags := hclsyntax.ParseTemplate(content, name, hcl.InitialPos)
			if !diags.HasErrors() {
				return expr
			}
		}
	}
	rng := hcl.Range{
		Filename: name, Start: hcl.InitialPos,
		End: hcl.Pos{Line: 1 + bytes.Count(content, []byte("\n")), Column: 1, Byte: len(content)},
	}
	return plainText(string(content), rng)
}

func plainText(s string, rng hcl.Range) *hclsyntax.TemplateExpr {
	return &hclsyntax.TemplateExpr{
		Parts:    []hclsyntax.Expression{&hclsyntax.LiteralValueExpr{Val: cty.StringVal(s), SrcRange: rng}},
		SrcRange: rng,
	}
}

// bind connects the variables of a template with the values of the call.
func (r *resolver) bind(expr, values hclsyntax.Expression) {
	o, _ := r.object(values)
	if o == nil {
		return
	}
	_ = hclsyntax.VisitAll(expr, func(node hclsyntax.Node) hcl.Diagnostics {
		if ref, ok := node.(*hclsyntax.ScopeTraversalExpr); ok && r.spend(1) {
			if value, ok := o.entries[ref.Traversal.RootName()]; ok && value.why == "" {
				r.bound[ref] = value.expr
			}
		}
		return nil
	})
}
