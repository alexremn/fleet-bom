// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"bytes"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

const definitionsKey = "container_definitions"

// content says what an expression holds.
type content int

const (
	anything   content = iota // only its "image" members matter
	containers                // a container or a list of them: a gap is a note
	named                     // a map from name to container
)

// containerDefinitions reads an ECS task: a list of containers as JSON or,
// for a module, a map or list of containers.
func (x *extraction) containerDefinitions(expr hclsyntax.Expression, holds content) {
	w := imageWalk{x: x, seen: map[hclsyntax.Expression]bool{}, notes: true, inputs: holds == named}
	w.walk(expr, expr.Range(), holds)
}

// imageWalk collects the "image" members of a tree of objects and lists.
type imageWalk struct {
	x      *extraction
	seen   map[hclsyntax.Expression]bool
	notes  bool // an image that cannot be resolved is a note
	inputs bool // the inputs of a module, which have more names for an image
	found  int  // images and notes
}

func (w *imageWalk) walk(expr hclsyntax.Expression, at hcl.Range, holds content) {
	reduced := w.x.reduce(expr)
	if w.seen[reduced.expr] || !w.x.enter() {
		return
	}
	defer func() { w.x.depth-- }()
	w.seen[reduced.expr] = true
	if reduced.why != "" {
		// One of several values is used: look into all of them.
		exprs, complete := w.x.alternatives(expr)
		if !complete || slices.Contains(exprs, reduced.expr) {
			w.gap(at, holds, reduced.why)
		}
		for _, alternative := range exprs {
			w.walk(alternative, at, holds)
		}
		return
	}
	switch e := reduced.expr.(type) {
	case *hclsyntax.ObjectConsExpr:
		w.object(e, holds)
	case *hclsyntax.TupleConsExpr:
		for _, element := range e.Exprs {
			w.walk(element, element.Range(), min(holds, containers))
		}
	case *hclsyntax.ConditionalExpr:
		w.walk(e.TrueResult, at, holds)
		w.walk(e.FalseResult, at, holds)
	case *hclsyntax.ForExpr:
		before := w.found
		w.walk(e.CollExpr, at, anything)
		w.x.loop(e.ValVar, iterator{e.CollExpr, 1}, func() { w.walk(e.ValExpr, at, anything) })
		if w.found == before {
			w.gap(at, holds, describe(e))
		}
	case *hclsyntax.TemplateJoinExpr:
		w.walk(e.Tuple, at, holds)
	case *hclsyntax.FunctionCallExpr:
		if readsFile(e) && holds > anything {
			w.file(e, at, holds)
			return
		}
		if !passesThrough(e.Name) {
			w.gap(at, holds, describe(e))
			holds = anything
		}
		for _, arg := range e.Args {
			w.walk(arg, arg.Range(), holds)
		}
	case *hclsyntax.TemplateExpr:
		if holds > anything {
			w.found++
			w.x.imagesInJSON(e)
			for _, part := range e.Parts { // "[${jsonencode(local.app)}]"
				w.walk(part, part.Range(), anything)
			}
		}
	case *hclsyntax.LiteralValueExpr: // null
	default:
		w.gap(at, holds, describe(e))
	}
}

// file reads container definitions that are in a file of their own.
func (w *imageWalk) file(e *hclsyntax.FunctionCallExpr, at hcl.Range, holds content) {
	expr, why := w.x.insert(e, definitionsKey)
	if why != "" {
		w.gap(at, holds, why)
		for _, arg := range e.Args {
			w.walk(arg, arg.Range(), anything)
		}
		return
	}
	w.found++
	if expr != nil {
		w.walk(expr, expr.Range(), holds)
	}
}

func (w *imageWalk) object(e *hclsyntax.ObjectConsExpr, holds content) {
	inner := anything
	if holds == named {
		inner = containers
	}
	var members settings // read only when a tag is looked for
	member := func(name string) (entry, bool) {
		if members == nil {
			members = settings{}
			for _, item := range e.Items {
				if !isNull(item.ValueExpr) {
					members[selector(w.x.key(item.KeyExpr), item.KeyExpr).value] = entry{expr: item.ValueExpr}
				}
			}
		}
		v, ok := members[name]
		return v, ok
	}
	for _, item := range e.Items {
		if isNull(item.ValueExpr) {
			continue
		}
		key := selector(w.x.key(item.KeyExpr), item.KeyExpr).value
		switch {
		case key == definitionsKey && holds == anything: // services = { web = { container_definitions = ... } }
			w.x.containerDefinitions(item.ValueExpr, named)
		case holds == named || !w.setting(key, entry{expr: item.ValueExpr}, member):
			w.walk(item.ValueExpr, item.ValueExpr.Range(), inner)
		}
	}
}

func (w *imageWalk) gap(at hcl.Range, holds content, why string) {
	if holds > anything {
		w.found++
		w.x.note(at, "container_definitions not resolved completely: "+why)
	}
}

// passesThrough reports whether a function returns what it is given, as far
// as images are concerned.
func passesThrough(function string) bool {
	switch function {
	case "jsonencode", "jsondecode", "concat", "merge", "flatten", "tolist", "toset", "tomap", "values", "compact",
		"distinct", "reverse", "coalesce", "coalescelist", "try", "sensitive", "nonsensitive":
		return true
	}
	return false
}

// fillGaps makes a JSON text with unresolved parts readable. Where a value is
// expected the gap becomes a string. Between values ("{...}${var.more}") it is
// removed, and its line, counted from 1, is returned.
func fillGaps(text []byte) (filled []byte, removed []int) {
	gap := []byte(unresolved)
	inString, last, line := false, byte('['), 1
	for i := 0; i < len(text); {
		c := text[i]
		if !inString && bytes.HasPrefix(text[i:], gap) {
			rest := text[i:]
			for bytes.HasPrefix(rest, gap) {
				rest = rest[len(gap):]
			}
			i = len(text) - len(rest)
			next := bytes.TrimLeft(rest, " \t\r\n")
			endsValue := len(next) == 0 || slices.Contains([]byte(",]}"), next[0])
			if last == ':' || endsValue && (last == '[' || last == ',') {
				filled = append(filled, `"`+unresolved+`"`...)
				last = '"'
			} else {
				removed = append(removed, line)
			}
			continue
		}
		switch {
		case inString && c == '\\' && i+1 < len(text):
			filled = append(filled, c)
			i++
			c = text[i]
		case c == '"':
			inString = !inString
		}
		if c == '\n' {
			line++
		}
		if !slices.Contains([]byte(" \t\r\n"), c) {
			last = c
		}
		filled = append(filled, c)
		i++
	}
	return filled, removed
}
