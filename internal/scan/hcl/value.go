// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"strings"
	"unicode"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	// maxWork bounds the evaluation of one module, in visited expressions and
	// blocks of 16 copied bytes: a few seconds at most.
	maxWork = 20_000_000
	// maxDepth bounds how deep references, templates and objects are followed.
	maxDepth = 1000
	// maxPart is the longest value that is inserted into a template.
	maxPart = 64 << 10
)

// resolver evaluates expressions without calling any function. References are
// followed to the expression that defines them, so every result still knows
// its file and line.
type resolver struct {
	defs    definitions
	changed definitions // values that replace those of defs
	src     map[string][]byte
	outside *outside
	// variableFiles are the paths of the variable files of the module.
	variableFiles map[string]bool
	bound         map[*hclsyntax.ScopeTraversalExpr]hclsyntax.Expression // variables of templatefile()
	budget        *int
	depth         int
	// iterators holds the loops around the expression being read: "each",
	// the name of a dynamic block, the variable of a for expression.
	iterators map[string]iterator
	reduced   map[hclsyntax.Expression]reduction
	texts     map[hclsyntax.Expression]text
	objects   map[hclsyntax.Expression]*object
}

// reduction is an expression with its references followed; why says what
// stopped it, "" when nothing did.
type reduction struct {
	expr hclsyntax.Expression
	why  string
}

// iterator is the source of a loop variable. steps is how many parts of a
// reference name the element: 2 for each.value, 1 for the x of "for x in".
type iterator struct {
	collection hclsyntax.Expression
	steps      int
}

func newResolver(defs, changed definitions, src map[string][]byte, files *outside, budget *int) *resolver {
	return &resolver{
		defs: defs, changed: changed, src: src, outside: files, budget: budget,
		bound:     map[*hclsyntax.ScopeTraversalExpr]hclsyntax.Expression{},
		iterators: map[string]iterator{},
		reduced:   map[hclsyntax.Expression]reduction{},
		texts:     map[hclsyntax.Expression]text{},
		objects:   map[hclsyntax.Expression]*object{},
	}
}

// definition returns the value of "var.name" or "local.name", or nil.
func (r *resolver) definition(name string) hclsyntax.Expression {
	if expr := r.changed[name]; expr != nil {
		return expr
	}
	return r.defs[name]
}

// isDefined reports whether a reference starts with var.name or local.name.
func isDefined(t hcl.Traversal) bool {
	return len(t) > 1 && (t.RootName() == "var" || t.RootName() == "local")
}

// spend takes n units of work from the budget and reports whether any is left.
func (r *resolver) spend(n int) bool {
	*r.budget -= n
	return *r.budget > 0
}

// enter guards a recursive step; the caller must decrement depth when it is true.
func (r *resolver) enter() bool {
	if r.depth >= maxDepth || !r.spend(1) {
		return false
	}
	r.depth++
	return true
}

// reduce follows parentheses, "${x}" wrappers and references to variables,
// locals and their members.
func (r *resolver) reduce(expr hclsyntax.Expression) reduction {
	switch expr.(type) {
	case *hclsyntax.ParenthesesExpr, *hclsyntax.TemplateWrapExpr, *hclsyntax.ScopeTraversalExpr,
		*hclsyntax.RelativeTraversalExpr, *hclsyntax.IndexExpr:
	default:
		return reduction{expr: expr}
	}
	if done, ok := r.reduced[expr]; ok {
		return done
	}
	if !r.enter() {
		return reduction{expr, "references are nested too deeply"}
	}
	defer func() { r.depth-- }()
	r.reduced[expr] = reduction{expr, "reference to itself"} // seen only by a cycle
	done := r.follow(expr)
	r.reduced[expr] = done
	return done
}

func (r *resolver) follow(expr hclsyntax.Expression) reduction {
	switch e := expr.(type) {
	case *hclsyntax.ParenthesesExpr:
		return r.reduce(e.Expression)
	case *hclsyntax.TemplateWrapExpr:
		return r.reduce(e.Wrapped)
	case *hclsyntax.ScopeTraversalExpr:
		return r.reference(e)
	case *hclsyntax.RelativeTraversalExpr:
		return r.members(expr, r.reduce(e.Source), e.Traversal)
	case *hclsyntax.IndexExpr:
		key := selector(r.text(e.Key), e.Key)
		if key.why != "" {
			return reduction{expr, key.why}
		}
		name := quote(key.value)
		if key.isReferenced() {
			name = references(e.Key)
		}
		return r.member(expr, r.reduce(e.Collection), key.value, name)
	}
	return reduction{expr: expr}
}

// reference resolves var.x, local.x and what follows.
func (r *resolver) reference(e *hclsyntax.ScopeTraversalExpr) reduction {
	if value := r.bound[e]; value != nil {
		return r.members(e, r.reduce(value), e.Traversal[1:])
	}
	if !isDefined(e.Traversal) {
		return reduction{e, render(e.Traversal) + " is not known statically"}
	}
	name := render(e.Traversal[:2])
	def := r.definition(name)
	switch {
	case def == nil && e.Traversal.RootName() == "var":
		return reduction{e, name + " has no default"}
	case def == nil:
		return reduction{e, name + " is not declared here"}
	case isNull(def):
		return reduction{e, name + " is null"}
	}
	return r.members(e, r.reduce(def), e.Traversal[2:])
}

func (r *resolver) members(at hclsyntax.Expression, from reduction, steps hcl.Traversal) reduction {
	for _, step := range steps {
		key, ok := stepKey(step)
		if !ok {
			return reduction{at, "splat expression"}
		}
		from = r.member(at, from, key, quote(key))
	}
	return from
}

// member returns one element of an object or a tuple; shown is the key as it
// may appear in a message.
func (r *resolver) member(at hclsyntax.Expression, from reduction, key, shown string) reduction {
	if from.why != "" {
		return reduction{at, from.why}
	}
	if tuple, ok := from.expr.(*hclsyntax.TupleConsExpr); ok {
		if i, ok := index(key); ok && i < len(tuple.Exprs) {
			return r.reduce(tuple.Exprs[i])
		}
		return reduction{at, "no element " + shown}
	}
	o, why := r.object(from.expr)
	if o == nil {
		return reduction{at, why}
	}
	e, ok := o.entries[key]
	switch {
	case ok && e.why != "":
		return reduction{at, e.why}
	case ok:
		return r.reduce(e.expr)
	case o.open != "":
		return reduction{at, o.open}
	}
	return reduction{at, "no attribute " + shown}
}

// text evaluates an expression to text. Everything that would need a
// decision or a function call is model.Unknown.
func (r *resolver) text(expr hclsyntax.Expression) text {
	if done, ok := r.texts[expr]; ok {
		return done
	}
	if !r.enter() {
		return text{value: model.Unknown, why: "expressions are nested too deeply"}
	}
	defer func() { r.depth-- }()
	r.texts[expr] = text{value: model.Unknown, why: "reference to itself"} // seen only by a cycle
	reduced := r.reduce(expr)
	done := r.evaluate(reduced)
	if reduced.expr != expr && len(expr.Variables()) > 0 {
		done = referenced(done)
	}
	r.texts[expr] = done
	return done
}

func (r *resolver) evaluate(reduced reduction) text {
	if reduced.why != "" {
		return text{value: model.Unknown, why: reduced.why}
	}
	switch e := reduced.expr.(type) {
	case *hclsyntax.LiteralValueExpr:
		if value, ok := r.literal(e); ok {
			return r.written(value, e)
		}
		return text{value: model.Unknown, why: "null"}
	case *hclsyntax.TemplateExpr:
		t, _ := r.template(e)
		return t
	}
	return text{value: model.Unknown, why: describe(reduced.expr)}
}

// template concatenates the parts of a template. lines holds, for every line
// of the result, the line of the file it comes from.
func (r *resolver) template(e *hclsyntax.TemplateExpr) (t text, lines []int) {
	var b strings.Builder
	why := ""
	lines = []int{e.SrcRange.Start.Line}
	for i, part := range e.Parts {
		rng := part.Range()
		t := r.partText(part)
		_, isLiteral := part.(*hclsyntax.LiteralValueExpr)
		if why == "" {
			why = t.why
		}
		if !r.spend(1 + len(t.value)/16) {
			return text{value: model.Unknown, why: "value is too long"}, []int{e.SrcRange.Start.Line}
		}
		b.WriteString(t.withMarks())
		start := r.startLine(part)
		if i == 0 {
			lines[0] = start
		}
		for k := range strings.Count(t.value, "\n") {
			line := start
			if isLiteral {
				line = min(line+k+1, max(line, rng.End.Line))
			}
			lines = append(lines, line)
		}
		// After a line break the next part starts on its own line.
		if i+1 < len(e.Parts) && strings.HasSuffix(t.value, "\n") {
			lines[len(lines)-1] = r.startLine(e.Parts[i+1])
		}
	}
	return fromMarked(b.String(), why), lines
}

// startLine returns the line on which a part of a template starts. The range
// of a literal includes the line breaks that a "~}" before it removes.
func (r *resolver) startLine(part hclsyntax.Expression) int {
	rng := part.Range()
	literal, isLiteral := part.(*hclsyntax.LiteralValueExpr)
	src := r.src[rng.Filename]
	if src == nil {
		src = r.outside.files[rng.Filename]
	}
	if !isLiteral || !rng.CanSliceBytes(src) {
		return rng.Start.Line
	}
	value, _ := r.literal(literal)
	return rng.Start.Line + max(0, leadingBreaks(string(rng.SliceBytes(src)))-leadingBreaks(value))
}

func leadingBreaks(s string) int {
	return strings.Count(s[:len(s)-len(strings.TrimLeftFunc(s, unicode.IsSpace))], "\n")
}

// partText returns the text of one part of a template.
func (r *resolver) partText(part hclsyntax.Expression) text {
	if literal, ok := part.(*hclsyntax.LiteralValueExpr); ok {
		value, _ := r.literal(literal)
		return r.written(value, literal)
	}
	t := r.text(part)
	if len(t.value) > maxPart {
		return text{value: model.Unknown, why: "value is too long"}
	}
	return t
}

// written returns the text of a literal and marks one from a variable file.
func (r *resolver) written(value string, e hclsyntax.Expression) text {
	if r.variableFiles[e.Range().Filename] {
		return fromVariableFile(value)
	}
	return text{value: value}
}

// literal returns the text of a constant; a number keeps its spelling, so
// that 1.30 is not 1.3. ok is false for null.
func (r *resolver) literal(e *hclsyntax.LiteralValueExpr) (value string, ok bool) {
	switch {
	case e.Val.IsNull() || !e.Val.IsKnown():
		return "", false
	case e.Val.Type() == cty.String:
		return unmark.Replace(e.Val.AsString()), true
	case e.Val.Type() == cty.Number:
		return r.source(e.SrcRange), true
	case e.Val.Type() == cty.Bool && e.Val.True():
		return "true", true
	}
	return "false", true
}

// source returns the text of a range as written.
func (r *resolver) source(rng hcl.Range) string {
	if src := r.src[rng.Filename]; rng.CanSliceBytes(src) {
		return string(rng.SliceBytes(src))
	}
	return ""
}
