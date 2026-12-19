// SPDX-License-Identifier: Apache-2.0

package gha

import (
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	exprOpen  = "${{"
	exprClose = "}}"
)

// part is a piece of a scalar: literal text, or one "${{ ... }}".
type part struct {
	text string
	expr bool
}

// line is one line of a scalar, trimmed. An expression is never cut in two.
type line struct {
	parts []part
	no    int // line in the file
}

// source returns the line as written.
func (l line) source() string {
	return l.render(func(expr string) string { return expr })
}

// masked returns the line with model.Unknown in place of every expression.
func (l line) masked() string {
	return l.render(func(string) string { return model.Unknown })
}

func (l line) render(resolve func(expr string) string) string {
	var out strings.Builder
	for _, p := range l.parts {
		if p.expr {
			out.WriteString(resolve(p.text))
		} else {
			out.WriteString(p.text)
		}
	}
	return out.String()
}

// splitExpressions cuts text at its expressions. One that is not closed
// reaches to the end.
func splitExpressions(text string) []part {
	var parts []part
	for text != "" {
		start := strings.Index(text, exprOpen)
		if start != 0 {
			if start < 0 {
				start = len(text)
			}
			parts = append(parts, part{text: text[:start]})
			text = text[start:]
			continue
		}
		end := expressionEnd(text)
		parts = append(parts, part{text: text[:end], expr: true})
		text = text[end:]
	}
	return parts
}

// expressionEnd skips string literals: "${{ format('}}') }}" is one expression.
func expressionEnd(text string) int {
	quoted := false
	for i := len(exprOpen); i < len(text); i++ {
		switch {
		case text[i] == '\'':
			quoted = !quoted
		case !quoted && strings.HasPrefix(text[i:], exprClose):
			return i + len(exprClose)
		}
	}
	return len(text)
}

// scalarLines returns the non-blank lines of a scalar, at least one.
func (f *file) scalarLines(n *yaml.Node) []line {
	if n.ShortTag() == nullTag || !f.spend(1+len(n.Value)/bytesPerVisit) {
		return []line{{no: n.Line}}
	}
	first, perLine := n.Line, 0
	switch {
	case n.Style&yaml.LiteralStyle != 0:
		first, perLine = n.Line+1, 1 // n.Line is the line of the "|"
	case n.Style&yaml.FoldedStyle != 0:
		first = n.Line + 1
	}

	var lines []line
	index := 0
	current := line{no: first}
	flush := func() {
		if current.parts = trim(current.parts); len(current.parts) > 0 {
			lines = append(lines, current)
		}
		current = line{no: first + index*perLine}
	}
	for _, p := range splitExpressions(n.Value) {
		if p.expr {
			current.parts = append(current.parts, p)
			index += strings.Count(p.text, "\n")
			continue
		}
		for i, text := range strings.Split(p.text, "\n") {
			if i > 0 {
				index++
				flush()
			}
			current.parts = append(current.parts, part{text: text})
		}
	}
	flush()
	if len(lines) == 0 {
		return []line{{no: n.Line}}
	}
	return lines
}

// trim removes blanks at both ends of a line, and empty literal parts.
func trim(parts []part) []part {
	var kept []part
	for i, p := range parts {
		if !p.expr && i == 0 {
			p.text = strings.TrimLeft(p.text, " \t\r")
		}
		if !p.expr && i == len(parts)-1 {
			p.text = strings.TrimRight(p.text, " \t\r")
		}
		if p.text != "" {
			kept = append(kept, p)
		}
	}
	return kept
}
