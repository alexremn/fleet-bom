// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"bytes"
	"cmp"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/model"
)

// generatedCode is the text of one generated file. A value that Terragrunt
// inserts is not filled in, because it can be a secret or unknown. A name
// stands for it, which bind connects with the value. Only a value that is code
// itself is filled in: lines of their own, outside of a string.
type generatedCode struct {
	x         *extraction
	name      string
	shown     bytes.Buffer              // with every insertion as written
	code      bytes.Buffer              // with a name for it, of the same length
	lines     []int                     // line of the Terragrunt file, by line of the text
	parts     []insertion               // in order
	filledIn  []*hclsyntax.TemplateExpr // the texts that the code consists of
	inStrings map[hclsyntax.Expression]bool
	isRead    map[*hclsyntax.TemplateExpr]bool // texts of which earlier versions had every part
	nowRead   map[*hclsyntax.TemplateExpr]bool // and those that this version completes
	isTooLong bool
	endsLine  bool
}

// insertion is an inserted value, or the start of one that is filled in.
type insertion struct {
	expr       hclsyntax.Expression
	start, end int
	isFilledIn bool
	isLine     bool // nothing else is on its line
}

// parse returns the code as a tree, or the problem with it.
func (g *generatedCode) parse(content *hclsyntax.TemplateExpr) (*hclsyntax.Body, *model.Warning) {
	g.inStrings = map[hclsyntax.Expression]bool{}
	for {
		g.shown.Reset()
		g.code.Reset()
		g.lines, g.parts, g.filledIn, g.endsLine = []int{0}, nil, nil, true
		g.nowRead = map[*hclsyntax.TemplateExpr]bool{}
		g.write(content)
		if g.x.outside.left -= g.code.Len(); g.isTooLong || g.x.outside.left < 0 {
			g.nowRead[content] = true // no other version is much shorter
			return nil, &model.Warning{Code: model.WarnTooLarge, Message: fmt.Sprintf(
				"generated code not read: with it there are more than %d MiB of HCL in this file, or it refers to itself", maxModuleBytes>>20)}
		}
		tokens, _ := hclsyntax.LexConfig(g.code.Bytes(), g.name, hcl.InitialPos)
		if line, problem := tooComplex(tokens); line > 0 {
			return nil, &model.Warning{Code: model.WarnParse, Line: g.line(line), Message: "generated code not read: " + problem}
		}
		if g.place(tokens) { // else code was filled into a string
			break
		}
	}
	body, line, problem := parse(g.code.Bytes(), g.name)
	if problem == "" {
		return body, nil
	}
	// The code is valid only after Terragrunt has filled it in, so this is no
	// error of the file. The detail can quote a value.
	problem, _, _ = strings.Cut(problem, ": ")
	return nil, &model.Warning{
		Code: model.NoteUnresolved, Line: g.line(line), Message: clean("generated code is not readable as Terraform code: " + problem),
	}
}

func (g *generatedCode) write(e *hclsyntax.TemplateExpr) {
	if !g.x.enter() {
		g.isTooLong = true
		return
	}
	defer func() { g.x.depth-- }()
	g.filledIn = append(g.filledIn, e)
	isAll := true
	for i, part := range e.Parts {
		if g.isTooLong {
			return
		}
		if _, isLiteral := part.(*hclsyntax.LiteralValueExpr); isLiteral {
			t, lines := g.x.template(&hclsyntax.TemplateExpr{Parts: e.Parts[i : i+1], SrcRange: part.Range()})
			g.text(t.value, lines)
			continue
		}
		if inner := g.directive(part); inner != nil {
			g.write(inner)
			isAll = isAll && g.isComplete(part)
			continue
		}
		isLine := g.isBeforeBreak(e.Parts[i+1:]) && g.isAfterBreak()
		value, isText := g.x.reduce(part).expr.(*hclsyntax.TemplateExpr)
		if isText && !g.inStrings[part] && (isLine || strings.Contains(g.x.text(value).value, "\n")) {
			g.parts = append(g.parts, insertion{expr: part, start: g.code.Len(), end: g.code.Len(), isFilledIn: true})
			g.write(value)
			isAll = isAll && g.isComplete(value)
			continue
		}
		g.insert(part, isLine)
	}
	if isAll {
		g.nowRead[e] = true
	}
}

// isComplete reports whether every part of a text was in this version of the
// code or an earlier one: both sides of a condition, the body of a loop.
func (g *generatedCode) isComplete(expr hclsyntax.Expression) bool {
	switch e := expr.(type) {
	case *hclsyntax.TemplateExpr:
		return g.isRead[e] || g.nowRead[e]
	case *hclsyntax.ConditionalExpr:
		return g.isComplete(e.TrueResult) && g.isComplete(e.FalseResult)
	case *hclsyntax.TemplateJoinExpr:
		if loop, ok := e.Tuple.(*hclsyntax.ForExpr); ok {
			return g.isComplete(loop.ValExpr)
		}
	}
	return true
}

// text adds a literal; lines are those of the file, by line of the literal.
func (g *generatedCode) text(value string, lines []int) {
	if g.code.Len()+len(value) > g.x.outside.left {
		g.isTooLong = true
		return
	}
	if g.endsLine {
		g.lines[len(g.lines)-1] = lines[0]
	}
	g.lines = append(g.lines, lines[1:]...)
	g.endsLine = strings.HasSuffix(value, "\n") || g.endsLine && value == ""
	g.shown.WriteString(value)
	g.code.WriteString(value)
}

// insert adds a value as the interpolation of a string, which place changes
// where there is no string.
func (g *generatedCode) insert(part hclsyntax.Expression, isLine bool) {
	written := g.x.resolver.source(part.Range())
	if !strings.HasPrefix(written, "%{") {
		written = "${" + written + "}"
	}
	line := part.Range().Start.Line
	start := g.code.Len()
	g.parts = append(g.parts, insertion{expr: part, start: start, end: start + len(written), isLine: isLine})
	if g.endsLine {
		g.lines[len(g.lines)-1] = line
	}
	g.endsLine = false
	g.shown.WriteString(written)
	g.code.WriteString("${" + placeholder(len(g.parts), len(written)-len("${}")) + "}")
}

// placeholder returns the n-th name, cut or filled up to a length.
func placeholder(n, length int) string {
	name := fmt.Sprintf("x%d", n)
	return (name + strings.Repeat("_", max(0, length-len(name))))[:length]
}

// directive returns the text that a "%{ if }" or "%{ for }" over several lines
// inserts; nil for anything else.
func (g *generatedCode) directive(part hclsyntax.Expression) *hclsyntax.TemplateExpr {
	if written := g.x.resolver.source(part.Range()); !strings.HasPrefix(written, "%{") || !strings.Contains(written, "\n") {
		return nil
	}
	var inner hclsyntax.Expression
	switch e := part.(type) {
	case *hclsyntax.ConditionalExpr:
		if inner = e.TrueResult; g.isComplete(inner) {
			inner = e.FalseResult
		}
	case *hclsyntax.TemplateJoinExpr:
		if loop, ok := e.Tuple.(*hclsyntax.ForExpr); ok {
			inner = loop.ValExpr
		}
	}
	template, _ := inner.(*hclsyntax.TemplateExpr)
	return template
}

func (g *generatedCode) isAfterBreak() bool {
	before := bytes.TrimRight(g.code.Bytes(), " \t")
	return len(before) == 0 || before[len(before)-1] == '\n'
}

func (g *generatedCode) isBeforeBreak(rest []hclsyntax.Expression) bool {
	if len(rest) == 0 {
		return true
	}
	literal, ok := rest[0].(*hclsyntax.LiteralValueExpr)
	if !ok {
		return false
	}
	value, _ := g.x.literal(literal)
	return strings.HasPrefix(strings.TrimLeft(value, " \t\r"), "\n")
}

// place gives every insertion the form that its place needs. In a string it
// stays an interpolation. Elsewhere, and in the label of a block, it becomes a
// name. A line that is not known is left out, with a note. It returns false
// when code was filled into a string, where it must stay a value.
func (g *generatedCode) place(tokens hclsyntax.Tokens) bool {
	next, isPlaced := 0, true
	var inString []bool // open strings and the sequences in them
	inHeader, inLabel := false, false
	for i, token := range tokens {
		isText := len(inString) > 0 && inString[len(inString)-1]
		if len(inString) == 0 {
			inHeader = isHeader(tokens, i, inHeader)
		}
		if token.Type == hclsyntax.TokenOQuote && !isText {
			inLabel = inHeader
		}
		for ; next < len(g.parts) && g.parts[next].start < token.Range.End.Byte; next++ {
			switch part := g.parts[next]; {
			case part.isFilledIn && isText:
				g.inStrings[part.expr] = true
				isPlaced = false
			case !part.isFilledIn && (!isText || inLabel):
				g.rename(next)
			}
		}
		switch token.Type {
		case hclsyntax.TokenOQuote, hclsyntax.TokenOHeredoc:
			inString = append(inString, true)
		case hclsyntax.TokenTemplateInterp, hclsyntax.TokenTemplateControl:
			inString = append(inString, false)
		case hclsyntax.TokenCQuote, hclsyntax.TokenCHeredoc, hclsyntax.TokenTemplateSeqEnd:
			inString = inString[:max(0, len(inString)-1)]
			inLabel = inLabel && len(inString) > 0
		}
	}
	return isPlaced
}

// isHeader reports whether a token outside of strings belongs to the names of
// a block: type "label" {.
func isHeader(tokens hclsyntax.Tokens, i int, before bool) bool {
	switch tokens[i].Type {
	case hclsyntax.TokenIdent:
		return before || i == 0 || bytes.HasSuffix(tokens[i-1].Bytes, []byte("\n"))
	case hclsyntax.TokenOQuote, hclsyntax.TokenCQuote:
		return before
	}
	return false
}

// rename makes a name of an insertion, or spaces of an unknown line.
func (g *generatedCode) rename(n int) {
	part := &g.parts[n]
	name := placeholder(n+1, part.end-part.start)
	if why := g.x.text(part.expr).why; part.isLine && why != "" {
		g.x.note(part.expr.Range(), "line of generated code not resolved statically: "+why)
		name = strings.Repeat(" ", len(name))
	}
	copy(g.code.Bytes()[part.start:part.end], name)
}

// line returns the line of the Terragrunt file for one of the code, from 1.
func (g *generatedCode) line(n int) int { return g.lines[min(max(n, 1), len(g.lines))-1] }

// within returns the insertions that a range has a part of.
func (g *generatedCode) within(rng hcl.Range) []insertion {
	first := sort.Search(len(g.parts), func(i int) bool { return g.parts[i].end > rng.Start.Byte })
	last := first
	for last < len(g.parts) && g.parts[last].start < rng.End.Byte {
		last++
	}
	return g.parts[first:last]
}

// bind connects every name in the tree of the code with the value it stands for.
func (g *generatedCode) bind(r *resolver, body *hclsyntax.Body) {
	_ = hclsyntax.VisitAll(body, func(node hclsyntax.Node) hcl.Diagnostics {
		switch n := node.(type) {
		case *hclsyntax.Block:
			for i, rng := range n.LabelRanges {
				if n.Labels[i] = g.nameAt(rng, n.Labels[i]); n.Type != "provider" {
					n.Labels[i] = unmark.Replace(n.Labels[i])
				}
			}
		case *hclsyntax.Attribute:
			n.Name = g.nameAt(n.NameRange, n.Name)
		case *hclsyntax.ObjectConsKeyExpr:
			if ref, ok := n.Wrapped.(*hclsyntax.ScopeTraversalExpr); ok && g.bindReference(r, ref) {
				n.ForceNonLiteral = true
			}
		case *hclsyntax.ScopeTraversalExpr:
			g.bindReference(r, n)
		}
		return nil
	})
}

// nameAt returns the name at a place, with marks where it was inserted.
func (g *generatedCode) nameAt(rng hcl.Range, name string) string {
	parts := g.within(rng)
	if len(parts) == 0 {
		return name
	}
	var b strings.Builder
	at := rng.Start.Byte
	for _, part := range parts {
		b.Write(g.code.Bytes()[at:part.start])
		if t := g.x.text(part.expr); t.why != "" {
			b.WriteString(unresolved)
		} else {
			b.WriteString(referenced(t).withMarks())
		}
		at = part.end
	}
	b.Write(g.code.Bytes()[at:rng.End.Byte])
	return strings.Trim(b.String(), `"`)
}

// bindReference makes a reference to a name of the code look like the
// expression it stands for, with the value of that one.
func (g *generatedCode) bindReference(r *resolver, ref *hclsyntax.ScopeTraversalExpr) bool {
	parts := g.within(ref.SrcRange)
	if len(parts) == 0 {
		return false
	}
	part := parts[0]
	t := g.x.text(part.expr)
	shown := cmp.Or(references(part.expr), describe(part.expr))
	if ref.SrcRange.Start.Byte < part.start || ref.SrcRange.End.Byte > part.end { // aws_${local.x}.id
		shown = clean(string(ref.SrcRange.SliceBytes(g.shown.Bytes())))
		t = text{value: unresolved, why: "part of a reference is inserted"}
	}
	ref.Traversal = hcl.Traversal{hcl.TraverseRoot{Name: shown, SrcRange: ref.SrcRange}}
	r.reduced[ref] = reduction{ref, t.why}
	if t.why == "" { // located where it is written, which says that it came through a reference
		r.reduced[ref] = reduction{expr: plainText(t.value, part.expr.Range())}
	}
	return true
}
