// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"maps"
	"slices"

	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// memberCost is what it takes to read the name of a member, in units of maxWork.
const memberCost = 20

// clusterValue is a Kubernetes version that a module is called with.
type clusterValue struct {
	entry
	input     string
	source    string // Component.Source of the file with the call
	isAssumed bool   // nothing says that the platform is EKS
}

// nestedVisit is one way to reach an object. The same local can be a setting
// of an EKS cluster in one module and of another platform in the next.
type nestedVisit struct {
	expr   hclsyntax.Expression
	of     *object // the result, for an argument of merge()
	at     place
	isSure bool
}

// nestedVersions looks for cluster versions in the objects of an argument:
// node groups, or all settings of a cluster. why says what decides whether the
// value is used, "" when nothing does.
func (x *extraction) nestedVersions(expr hclsyntax.Expression, p place, why string) {
	reduced := x.reduce(expr)
	visit := nestedVisit{expr: reduced.expr, at: p, isSure: why == ""}
	if x.visited[visit] || !x.enter() {
		return
	}
	defer func() { x.depth-- }()
	x.visited[visit] = true
	switch e := reduced.expr.(type) {
	case *hclsyntax.ObjectConsExpr:
		if o, _ := x.object(e); o != nil && x.spend(len(o.names)) {
			x.clusterVersion(o.settings(why), p)
			x.nestedMembers(e, o, p, why)
		}
	case *hclsyntax.TupleConsExpr:
		for _, element := range e.Exprs {
			x.nestedVersions(element, p, why)
		}
	case *hclsyntax.ConditionalExpr:
		x.nestedVersions(e.TrueResult, p, cmp.Or(why, describe(e)))
		x.nestedVersions(e.FalseResult, p, cmp.Or(why, describe(e)))
	case *hclsyntax.ForExpr:
		x.loop(e.ValVar, iterator{e.CollExpr, 1}, func() { x.nestedVersions(e.ValExpr, p, why) })
	case *hclsyntax.FunctionCallExpr:
		x.nestedInCall(e, p, why)
	case *hclsyntax.ScopeTraversalExpr:
		if loop, ok := x.iterators[e.Traversal.RootName()]; ok {
			if key, _ := stepKey(e.Traversal[len(e.Traversal)-1]); len(e.Traversal) == loop.steps && (loop.steps == 1 || key == "value") {
				x.nestedVersions(loop.collection, p, why) // with the names of the elements
				return
			}
			x.nestedAlternatives(e, p, why)
			return
		}
		x.nestedAlternatives(e, p, cmp.Or(why, reduced.why))
	case *hclsyntax.RelativeTraversalExpr, *hclsyntax.IndexExpr:
		x.nestedAlternatives(e, p, cmp.Or(why, reduced.why))
	}
}

// nestedAlternatives reads everything that a reference can stand for.
func (x *extraction) nestedAlternatives(expr hclsyntax.Expression, p place, why string) {
	exprs, complete := x.alternatives(expr)
	for _, alternative := range exprs {
		if alternative != expr {
			x.nestedVersions(alternative, p, why)
		} else if from := x.selectedFrom(expr); from != nil {
			x.nestedVersions(from, p, cmp.Or(why, describe(expr))) // it is not known which member is meant
		}
	}
	if !complete {
		x.note(expr.Range(), "cluster versions not read completely: too many alternatives")
	}
}

// selectedFrom returns the collection that an expression selects a member of,
// nil when there is none.
func (x *extraction) selectedFrom(expr hclsyntax.Expression) hclsyntax.Expression {
	switch e := expr.(type) {
	case *hclsyntax.FunctionCallExpr:
		if len(e.Args) > 0 {
			return e.Args[0]
		}
	case *hclsyntax.IndexExpr:
		return e.Collection
	case *hclsyntax.RelativeTraversalExpr:
		return e.Source
	case *hclsyntax.ScopeTraversalExpr:
		if isDefined(e.Traversal) && len(e.Traversal) > 2 {
			return x.definition(render(e.Traversal[:2]))
		}
	}
	return nil
}

func (x *extraction) nestedInCall(e *hclsyntax.FunctionCallExpr, p place, why string) {
	switch e.Name {
	case "merge":
		if o, _ := x.object(e); o != nil && x.spend(len(o.names)) {
			x.clusterVersion(o.settings(why), p)
			x.nestedInMerge(e, o, p, why)
		}
		return
	case "lookup", "element", "one":
		x.nestedAlternatives(e, p, cmp.Or(why, describe(e)))
		return
	case "coalesce", "coalescelist", "try": // one of the arguments
		why = cmp.Or(why, describe(e))
	default:
		if !passesThrough(e.Name) {
			why = cmp.Or(why, describe(e))
		}
	}
	for _, arg := range e.Args {
		x.nestedVersions(arg, p, why)
	}
}

// nestedInMerge reads the members of the arguments of merge(); o is its result.
func (x *extraction) nestedInMerge(e *hclsyntax.FunctionCallExpr, o *object, p place, why string) {
	visit := nestedVisit{e, o, p, why == ""}
	if x.visited[visit] || !x.enter() {
		return
	}
	defer func() { x.depth-- }()
	x.visited[visit] = true
	for _, arg := range e.Args {
		from := x.reduce(arg).expr
		if call, ok := from.(*hclsyntax.FunctionCallExpr); ok && call.Name == "merge" {
			x.nestedInMerge(call, o, p, why)
		} else if members, ok := from.(*hclsyntax.ObjectConsExpr); ok {
			x.nestedMembers(members, o, p, why)
		} else { // its own object: the result has only one value for a name
			x.nestedVersions(arg, p, why)
		}
	}
}

// nestedMembers reads the members of e that are part of the object o.
func (x *extraction) nestedMembers(e *hclsyntax.ObjectConsExpr, o *object, p place, why string) {
	for _, item := range e.Items {
		switch item.ValueExpr.(type) {
		case *hclsyntax.TemplateExpr, *hclsyntax.LiteralValueExpr:
			continue // no object
		}
		if !x.spend(memberCost) {
			return
		}
		name := x.key(item.KeyExpr)
		key := selector(name, item.KeyExpr)
		if key.why != "" { // what is written there still names a platform
			x.nestedVersions(item.ValueExpr, p.inside(name.own()), why)
			continue
		}
		if member, ok := o.entries[key.value]; !ok || member.expr == item.ValueExpr { // else overridden
			x.nestedVersions(item.ValueExpr, p.inside(key.value), cmp.Or(why, member.why))
		}
	}
}

// nestedInArguments reads the arguments of a module block. What for_each holds
// counts where each.value is used.
func (x *extraction) nestedInArguments(s settings, p place) {
	for _, name := range slices.Sorted(maps.Keys(s)) {
		if name != "for_each" {
			x.nestedVersions(s[name].expr, p.inside(name), s[name].why)
		}
	}
}

// foundVersion keeps a version until all calls are read. It is evaluated now,
// because the rest of the module can use up the budget.
func (x *extraction) foundVersion(input string, v entry, isAssumed bool) {
	x.versionOf(v)
	x.versions = append(x.versions, clusterValue{v, input, x.source, isAssumed})
}

// afterwards keeps a search for nested versions until all blocks are read. It
// has a budget of its own: a large table that many modules get must not keep
// the rest from being evaluated.
func (x *extraction) afterwards(search func()) {
	source, each := x.source, x.iterators["each"]
	x.nested = append(x.nested, func() {
		x.source = source
		if delete(x.iterators, "each"); each.collection != nil {
			x.iterators["each"] = each
		}
		search()
	})
}

// clusterVersions reports every version once, by the use that says most about it.
func (x *extraction) clusterVersions() {
	budget := x.budget
	x.budget = &x.outside.nestedWork
	for _, search := range x.nested {
		search()
	}
	x.budget, x.nested = budget, nil
	doubt := func(v clusterValue) (n int) {
		if v.isAssumed {
			n = 2
		}
		if v.why != "" {
			n++
		}
		return n
	}
	slices.SortStableFunc(x.versions, func(a, b clusterValue) int { return doubt(a) - doubt(b) })
	reported := map[hclsyntax.Expression]bool{}
	for _, v := range x.versions {
		if reported[v.expr] {
			continue
		}
		reported[v.expr] = true
		x.source = v.source
		if v.isAssumed {
			x.assumedEKS(v.input, v.entry)
		} else {
			x.eksReference(v.entry)
		}
	}
	x.versions = nil
}

// settings returns the members of an object that are not null; why says that
// the object may not be used.
func (o *object) settings(why string) settings {
	s := settings{}
	for _, name := range o.names {
		if e := o.entries[name]; !isNull(e.expr) {
			s[name] = entry{e.expr, cmp.Or(why, e.why)}
		}
	}
	return s
}
