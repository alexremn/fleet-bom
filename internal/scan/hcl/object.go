// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// entry is one member of an object or one attribute of a block. A non-empty
// why says that another value may take its place.
type entry struct {
	expr hclsyntax.Expression
	why  string
}

// object is a mapping whose values are not evaluated yet.
type object struct {
	entries map[string]entry
	names   []string // in order of first appearance
	open    string   // why there can be members that are not listed, or ""
	// computed are the names that came through a reference, with the reference.
	computed map[string]string
	// unnamed are the members whose names come from a variable file. They are
	// never selected, see selector.
	unnamed []unnamedEntry
}

type unnamedEntry struct {
	name, refs string
	expr       hclsyntax.Expression
}

func (o *object) set(name string, e entry) {
	if _, ok := o.entries[name]; !ok {
		o.names = append(o.names, name)
	}
	o.entries[name] = e
}

// compute notes that a name came through refs; "" when it did not.
func (o *object) compute(name, refs string) {
	if refs == "" {
		return
	}
	if o.computed == nil {
		o.computed = map[string]string{}
	}
	o.computed[name] = refs
}

// doubt marks every entry set so far as uncertain.
func (o *object) doubt(why string) {
	for _, name := range o.names {
		if e := o.entries[name]; e.why == "" {
			o.entries[name] = entry{e.expr, why}
		}
	}
}

// object reads an object constructor, a merge() of them, or the alternatives
// of a conditional, coalesce() or try(). It returns nil and the reason when
// the expression is something else.
func (r *resolver) object(expr hclsyntax.Expression) (*object, string) {
	reduced := r.reduce(expr)
	if reduced.why != "" {
		return nil, reduced.why
	}
	if done, ok := r.objects[reduced.expr]; ok {
		if done == nil {
			return nil, "reference to itself"
		}
		return done, ""
	}
	if !r.enter() {
		return nil, "expressions are nested too deeply"
	}
	defer func() { r.depth-- }()

	o := &object{entries: map[string]entry{}}
	r.objects[reduced.expr] = nil // seen only by a cycle
	switch e := reduced.expr.(type) {
	case *hclsyntax.ObjectConsExpr:
		r.construct(o, e)
	case *hclsyntax.FunctionCallExpr:
		switch e.Name {
		case "merge":
			for _, arg := range e.Args {
				r.merge(o, arg)
			}
		case "coalesce", "try":
			r.either(o, e.Args, e.Name+"() is not evaluated")
		default:
			o = nil
		}
	case *hclsyntax.ConditionalExpr:
		r.either(o, []hclsyntax.Expression{e.TrueResult, e.FalseResult}, describe(e))
	default:
		o = nil
	}
	if o == nil {
		delete(r.objects, reduced.expr)
		return nil, describe(reduced.expr)
	}
	r.objects[reduced.expr] = o
	return o, ""
}

func (r *resolver) construct(o *object, e *hclsyntax.ObjectConsExpr) {
	for _, item := range e.Items {
		key := r.key(item.KeyExpr)
		if usable := selector(key, item.KeyExpr); usable.why != "" {
			o.doubt("may be overridden: " + usable.why)
			o.open = usable.why
			if key.why == "" {
				o.unnamed = append(o.unnamed, unnamedEntry{key.value, references(item.KeyExpr), item.ValueExpr})
			}
			continue
		}
		if !r.spend(1) {
			return
		}
		o.set(key.value, entry{expr: item.ValueExpr})
		if key.isReferenced() {
			o.compute(key.value, cmp.Or(references(item.KeyExpr), aVariable))
		}
	}
}

// merge adds the entries of one argument of merge(): later ones win.
func (r *resolver) merge(o *object, arg hclsyntax.Expression) {
	if isNull(arg) {
		return
	}
	from, why := r.object(arg)
	if from != nil {
		why = from.open
	}
	if why != "" {
		o.doubt("may be overridden: " + why)
		o.open = why
	}
	if from == nil || !r.spend(len(from.names)+len(from.unnamed)) {
		return
	}
	o.unnamed = append(o.unnamed, from.unnamed...)
	for _, name := range from.names {
		o.set(name, from.entries[name])
		o.compute(name, from.computed[name])
	}
}

// either adds the entries of objects of which only one is used. The
// first one that has a name provides its value, and none is certain.
func (r *resolver) either(o *object, exprs []hclsyntax.Expression, why string) {
	for _, expr := range exprs {
		from, reason := r.object(expr)
		if from == nil {
			if !isNull(expr) {
				o.open = reason
			}
			continue
		}
		if from.open != "" {
			o.open = from.open
		}
		if !r.spend(len(from.names) + len(from.unnamed)) {
			return
		}
		o.unnamed = append(o.unnamed, from.unnamed...)
		for _, name := range from.names {
			if _, exists := o.entries[name]; !exists {
				o.set(name, entry{from.entries[name].expr, why})
				o.compute(name, from.computed[name])
			}
		}
	}
}

// key returns the name of an object member.
func (r *resolver) key(expr hclsyntax.Expression) text {
	if k, ok := expr.(*hclsyntax.ObjectConsKeyExpr); ok {
		if word := hcl.ExprAsKeyword(k.Wrapped); word != "" && !k.ForceNonLiteral {
			return text{value: word}
		}
		expr = k.Wrapped
	}
	return r.text(expr)
}
