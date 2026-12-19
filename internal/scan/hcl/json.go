// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"errors"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
	"github.com/alexremn/fleet-bom/internal/model"
)

// jsonText is a template that holds JSON, with the lines it comes from.
type jsonText struct {
	x       *extraction
	expr    *hclsyntax.TemplateExpr
	lines   []int          // line of the file, by line of the text
	reasons map[int]string // by line of the file: what its inserted parts depend on
}

// imagesInJSON reads container definitions written as JSON text.
func (x *extraction) imagesInJSON(e *hclsyntax.TemplateExpr) {
	t, lines := x.jsonTemplate(e)
	j := jsonText{x, e, lines, x.reasons(e)}
	document, gaps := fillGaps([]byte(markStrings(t.withMarks())))
	for _, line := range gaps {
		j.gap(j.at(line))
	}
	if scalars, err := jsonpos.Scalars(document); err != nil {
		j.unreadable(err, t.isReferenced())
	} else {
		j.images(scalars)
	}
	x.imagesInFragments(e)
}

// jsonTemplate is template for JSON text. A part that starts further down in
// the file than the text before it, after a "~}" or an interpolation of several
// lines, gets a line of its own. In a string that is not possible.
func (x *extraction) jsonTemplate(e *hclsyntax.TemplateExpr) (text, []int) {
	var b strings.Builder
	lines, endsLine, inString, escaped := []int{e.SrcRange.Start.Line}, false, false, false
	for i := range e.Parts {
		part, own := x.template(&hclsyntax.TemplateExpr{Parts: e.Parts[i : i+1], SrcRange: e.Parts[i].Range()})
		last := len(lines) - 1
		switch {
		case b.Len() == 0 || endsLine:
			lines[last] = own[0]
		case own[0] > lines[last] && !inString:
			b.WriteByte('\n')
			lines = append(lines, own[0])
			endsLine = true
		}
		lines = append(lines, own[1:]...)
		b.WriteString(part.withMarks())
		endsLine = strings.HasSuffix(part.value, "\n") || endsLine && part.value == ""
		for _, c := range []byte(part.value) {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = inString
			case c == '"':
				inString = !inString
			}
		}
	}
	return fromMarked(b.String(), ""), lines
}

// reasons explains the inserted parts of a template, by line.
func (x *extraction) reasons(e *hclsyntax.TemplateExpr) map[int]string {
	reasons := map[int]string{}
	for _, part := range e.Parts {
		if _, isLiteral := part.(*hclsyntax.LiteralValueExpr); !isLiteral {
			line := part.Range().Start.Line
			reasons[line] = clean(strings.TrimPrefix(reasons[line]+", "+via(part, x.text(part).why), ", "))
		}
	}
	return reasons
}

// at returns the position of a line of the text, counted from 1.
func (j jsonText) at(line int) hcl.Range {
	return hcl.Range{Filename: j.expr.SrcRange.Filename, Start: hcl.Pos{Line: j.lines[min(line, len(j.lines))-1]}}
}

func (j jsonText) gap(rng hcl.Range) {
	j.x.note(rng, "container_definitions not resolved completely: "+j.reasons[rng.Start.Line])
}

func (j jsonText) unreadable(err error, isReferenced bool) {
	line := 1
	var syntax *jsonpos.SyntaxError
	if errors.As(err, &syntax) {
		line = syntax.Line
	}
	rng, message := j.at(line), "container_definitions is not readable as JSON"
	if !j.x.isInserted(rng.Filename) && !isReferenced { // the error quotes the text
		message += ": " + err.Error()
	}
	j.x.warnings = append(j.x.warnings, model.Warning{
		Code: model.WarnParse, File: rng.Filename, Line: rng.Start.Line, Message: clean(message),
	})
}

func (j jsonText) images(scalars []jsonpos.Value) {
	for _, scalar := range scalars {
		rng, t := j.at(scalar.Line), fromMarked(scalar.Text, "")
		switch depth := len(scalar.Path); {
		case depth > 0 && strings.EqualFold(unmark.Replace(scalar.Path[depth-1]), "image"):
			reason := j.reasons[rng.Start.Line]
			shown := cmp.Or(reason, "a reference")
			c, ok := j.x.newImage(t, rng.Filename, shown, shown)
			if !ok {
				j.x.note(rng, "image not resolved statically: "+t.own()+": "+reason)
				continue
			}
			j.x.add(c, rng.Filename, rng.Start.Line, reason)
		case depth <= 1 && strings.Contains(scalar.Text, unresolved):
			j.gap(rng)
		}
	}
}

// imagesInFragments reads the parts of a JSON text that a condition or a loop
// inserts: whole containers or members of one, with stray commas. The note
// for the gap they leave is already given, so a failure adds nothing.
func (x *extraction) imagesInFragments(e *hclsyntax.TemplateExpr) {
	for _, part := range e.Parts {
		for _, fragment := range fragments(part) {
			if !x.enter() {
				return
			}
			t, lines := x.jsonTemplate(fragment)
			value := markStrings(t.withMarks())
			j := jsonText{x, fragment, lines, x.reasons(fragment)}
			document, _ := fillGaps([]byte("[" + withoutOuterCommas(value) + "]"))
			scalars, err := jsonpos.Scalars(document)
			if err != nil {
				document, _ = fillGaps([]byte("{" + withoutOuterCommas(value) + "}"))
				scalars, err = jsonpos.Scalars(document)
			}
			if err == nil {
				j.images(scalars)
			}
			x.imagesInFragments(fragment)
			x.depth--
		}
	}
}

// fragments returns the texts a template part chooses from or repeats.
func fragments(part hclsyntax.Expression) []*hclsyntax.TemplateExpr {
	switch e := part.(type) {
	case *hclsyntax.TemplateExpr:
		return []*hclsyntax.TemplateExpr{e}
	case *hclsyntax.TemplateWrapExpr:
		return fragments(e.Wrapped)
	case *hclsyntax.ParenthesesExpr:
		return fragments(e.Expression)
	case *hclsyntax.ConditionalExpr:
		return append(fragments(e.TrueResult), fragments(e.FalseResult)...)
	case *hclsyntax.TemplateJoinExpr:
		return fragments(e.Tuple)
	case *hclsyntax.ForExpr:
		return fragments(e.ValExpr)
	}
	return nil
}

// withoutOuterCommas blanks a comma at either end and keeps the lines.
func withoutOuterCommas(s string) string {
	const blanks = " \t\r\n" + unresolved
	if at := len(s) - len(strings.TrimLeft(s, blanks)); at < len(s) && s[at] == ',' {
		s = s[:at] + " " + s[at+1:]
	}
	if end := len(strings.TrimRight(s, blanks)); end > 0 && s[end-1] == ',' {
		s = s[:end-1] + " " + s[end:]
	}
	return s
}
