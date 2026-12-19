// SPDX-License-Identifier: Apache-2.0

package gha

import (
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	// maxCombinations bounds the values that multiplying lists gives a text.
	maxCombinations = 64
	// maxOutcomes bounds the work for a text with several expressions.
	maxOutcomes = 4096
)

// literal is one value a scalar can have.
type literal struct {
	text   string // model.Unknown stands for what could not be resolved
	raw    string // as written in the file
	file   string
	line   int
	via    string // "matrix.node"
	absent bool   // the value needs a key that its combination does not have
}

// scope is where the expressions of a step or a job are looked up.
type scope struct {
	path     string // the file
	matrix   *yaml.Node
	envs     []*yaml.Node // innermost first
	inputs   []declarations
	isCaller bool // the lookup comes from a file that this one calls
}

func (s scope) withEnv(env *yaml.Node) scope {
	s.envs = append([]*yaml.Node{env}, s.envs...)
	return s
}

// world is what the expressions of one text share: they are evaluated in the
// same job of the matrix and in the same run of the file. nil is not decided.
type world struct {
	job *combination
	run *run
}

// isProduct reports whether the values seen in w come from multiplying lists
// and not from entries that the files spell out.
func (w world) isProduct() bool {
	switch {
	case w.run == nil:
		return w.job != nil && w.job.isProduct
	case w.job != nil || w.run.call == nil:
		return true
	}
	return w.run.caller.isProduct()
}

// outcome is a value and the world in which the text has it.
type outcome struct {
	literal
	world world
}

// values returns the different values of a scalar, for every line and every
// combination of its expressions. A missing node has none, any other node has at least one.
func (f *file) values(n *yaml.Node, s scope) []literal {
	var values []literal
	seen := map[literal]bool{}
	for _, o := range f.outcomes(n, s, world{}) {
		if !seen[o.literal] {
			seen[o.literal] = true
			values = append(values, o.literal)
		}
	}
	return values
}

// outcomes evaluates a scalar in a world.
func (f *file) outcomes(n *yaml.Node, s scope, w world) []outcome {
	if n == nil {
		return nil
	}
	if n.Kind != yaml.ScalarNode {
		return []outcome{{literal{text: model.Unknown, raw: "a list or mapping", file: s.path, line: n.Line}, w}}
	}
	var found []outcome
	for _, l := range f.scalarLines(n) {
		masked := literal{text: l.masked(), raw: l.source(), file: s.path, line: l.no}
		kept := 0
		for _, o := range f.expand(l, s, w) {
			if !o.absent {
				found = append(found, o)
				kept++
			}
		}
		if kept == 0 {
			found = append(found, outcome{masked, w})
		}
	}
	return found
}

// partial is a text with some of its expressions evaluated.
type partial struct {
	picked []literal
	world  world
}

// expand evaluates the expressions of one line, from left to right.
func (f *file) expand(l line, s scope, w world) []outcome {
	masked := outcome{literal{text: l.masked(), raw: l.source(), file: s.path, line: l.no}, w}
	var exprs []string
	partials := []partial{{world: w}}
	for _, p := range l.parts {
		if !p.expr || slices.Contains(exprs, p.text) {
			continue
		}
		exprs = append(exprs, p.text)
		var next []partial
		for _, done := range partials {
			for _, o := range f.lookup(p.text, l.no, s, done.world) {
				next = append(next, partial{append(slices.Clip(done.picked), o.literal), o.world})
			}
			if len(exprs) > 1 && len(next) > maxOutcomes {
				return []outcome{masked}
			}
		}
		partials = next
	}

	var found []outcome
	for _, p := range partials {
		if len(l.parts) == 1 && len(exprs) == 1 {
			// The value is declared where the expression points to.
			found = append(found, outcome{p.picked[0], p.world})
			continue
		}
		text := l.render(func(expr string) string { return p.picked[slices.Index(exprs, expr)].text })
		if !f.spend(1 + len(text)/bytesPerVisit) {
			break
		}
		o := outcome{masked.literal, p.world}
		o.text, o.via = strings.TrimSpace(text), origins(p.picked)
		o.absent = slices.ContainsFunc(p.picked, func(v literal) bool { return v.absent }) && isBroken(o.text)
		found = append(found, o)
	}
	if len(exprs) < 2 {
		return found // a list of the file, however long
	}
	return boundProducts(found, masked)
}

// isBroken reports whether a text that lacks a value cannot be a reference or
// a version: "node:", ":26", "1.".
func isBroken(text string) bool {
	return text == "" || strings.ContainsAny(text[:1]+text[len(text)-1:], ":@/.")
}

// boundProducts replaces the outcomes that come from multiplying lists by one
// unknown value when there are too many of them.
func boundProducts(found []outcome, unknown outcome) []outcome {
	texts := map[string]bool{}
	for _, o := range found {
		if o.world.isProduct() && !o.absent {
			texts[o.text] = true
		}
	}
	if len(texts) <= maxCombinations {
		return found
	}
	listed := slices.DeleteFunc(found, func(o outcome) bool { return o.world.isProduct() })
	return append(listed, unknown)
}

func origins(picked []literal) string {
	var vias []string
	for _, v := range picked {
		if v.via != "" {
			vias = append(vias, v.via)
		}
	}
	return strings.Join(vias, ", ")
}

// reference is the only expression that is resolved: a plain context lookup.
var reference = regexp.MustCompile(`^\$\{\{\s*(?i:(matrix|env|inputs))((?:\.[A-Za-z_][A-Za-z0-9_-]*)+)\s*\}\}$`)

// lookup returns what an expression can stand for in a world, or one unknown
// value when it is not resolved. usedAt is the line of the expression.
func (f *file) lookup(expr string, usedAt int, s scope, w world) []outcome {
	unknown := literal{text: model.Unknown, raw: expr, file: s.path, line: usedAt}
	var found []outcome
	if m := reference.FindStringSubmatch(expr); m != nil {
		context, path := strings.ToLower(m[1]), strings.Split(m[2][1:], ".")
		named := unknown
		named.via = context + m[2]
		switch {
		case context == "matrix":
			found = f.matrixValues(path, s, w, named)
		case len(path) > 1:
			// Only a matrix holds objects.
		case context == "env":
			found = f.envValues(path[0], s, w, named.via)
		default:
			found = f.inputValues(path[0], s, w, named)
		}
	}
	if len(found) == 0 {
		return []outcome{{unknown, w}}
	}
	return found
}

// envValues reads the innermost "env" that sets the name. An "env" that is an
// expression may set it, so the outer ones do not count. The value may use
// the matrix; other expressions inside it are not followed.
func (f *file) envValues(name string, s scope, w world, via string) []outcome {
	for _, env := range s.envs {
		if env != nil && env.Kind != yaml.MappingNode && env.ShortTag() != nullTag {
			return nil
		}
		value := f.get(env, name)
		if value == nil {
			continue
		}
		if value.Kind != yaml.ScalarNode {
			return nil
		}
		var found []outcome
		for _, l := range f.scalarLines(value) {
			found = append(found, f.expand(l, scope{path: s.path, matrix: s.matrix}, w)...)
		}
		for i := range found {
			found[i].via = strings.TrimSuffix(via+", "+found[i].via, ", ")
		}
		return found
	}
	return nil
}

// declared returns the value an expression points to, one per line. It must
// be a literal: expressions inside it are not followed. unknown stands for
// the expression.
func (f *file) declared(n *yaml.Node, unknown literal) []literal {
	if n.Kind != yaml.ScalarNode {
		unknown.line = n.Line
		return []literal{unknown}
	}
	var found []literal
	for _, l := range f.scalarLines(n) {
		v := unknown
		v.text, v.raw, v.line = l.masked(), l.source(), l.no
		found = append(found, v)
	}
	return found
}
