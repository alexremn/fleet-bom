// SPDX-License-Identifier: Apache-2.0

package hcl

import "github.com/hashicorp/hcl/v2/hclsyntax"

const (
	// maxChoices bounds how many alternatives of one value are reported.
	maxChoices = 100
	// maxExpansions bounds the search for them.
	maxExpansions = 10_000
)

// choice is one text a value can have. sure is false when it is one of
// several, or when a function may still change it.
type choice struct {
	text
	expr hclsyntax.Expression // where the text is written
	sure bool
}

// choices returns the texts an expression can have. A name (an image, an
// engine, a Lambda runtime) must not disappear because a condition decides
// between two of them, so both are reported.
func (r *resolver) choices(value entry) []choice {
	exprs, complete := r.alternatives(value.expr)
	sure := complete && value.why == "" && len(exprs) == 1 && r.reduce(value.expr).expr == exprs[0]
	var found []choice
	for _, expr := range exprs {
		if !isNull(expr) || sure {
			t := r.text(expr)
			if at, from := value.expr.Range(), expr.Range(); at.Filename != from.Filename || from.Start.Byte < at.Start.Byte || from.End.Byte > at.End.Byte {
				t = referenced(t) // written elsewhere
			}
			found = append(found, choice{t, expr, sure})
		}
	}
	if !complete {
		found = append(found, choice{text: text{value: unresolved, why: "too many alternatives"}})
	}
	return found
}

// alternatives returns every expression that can provide the value of expr:
// both sides of a condition, the arguments of coalesce(), every row of a
// table read by an unknown key. An expression that cannot be followed is
// part of the list. complete is false when there are too many.
func (r *resolver) alternatives(expr hclsyntax.Expression) (exprs []hclsyntax.Expression, complete bool) {
	c := chooser{r: r}
	exprs = c.expand(expr)
	return exprs, !c.tooMany
}

type chooser struct {
	r       *resolver
	visits  int
	tooMany bool
}

func (c *chooser) expand(expr hclsyntax.Expression) []hclsyntax.Expression {
	if c.visits++; c.visits > maxExpansions || !c.r.enter() {
		c.tooMany = true
		return nil
	}
	defer func() { c.r.depth-- }()

	reduced := c.r.reduce(expr)
	switch e := reduced.expr.(type) {
	case *hclsyntax.ConditionalExpr:
		return c.expandAll([]hclsyntax.Expression{e.TrueResult, e.FalseResult})
	case *hclsyntax.FunctionCallExpr:
		if found := c.call(e); len(found) > 0 {
			return found
		}
	case *hclsyntax.ScopeTraversalExpr: // what follows is for paths that reduce could not follow
		if base, used := c.base(e); len(base) > 0 {
			return c.steps(e, base, len(e.Traversal)-used, func(i int) (string, bool) { return stepKey(e.Traversal[i+used]) })
		}
	case *hclsyntax.RelativeTraversalExpr:
		return c.steps(e, c.expand(e.Source), len(e.Traversal), func(i int) (string, bool) { return stepKey(e.Traversal[i]) })
	case *hclsyntax.IndexExpr:
		key := selector(c.r.text(e.Key), e.Key)
		return c.steps(e, c.expand(e.Collection), 1, func(int) (string, bool) { return key.value, key.why == "" })
	}
	return []hclsyntax.Expression{reduced.expr}
}

func (c *chooser) expandAll(exprs []hclsyntax.Expression) []hclsyntax.Expression {
	var found []hclsyntax.Expression
	seen := map[hclsyntax.Expression]bool{}
	for _, expr := range exprs {
		for _, f := range c.expand(expr) {
			if seen[f] {
				continue
			}
			if len(found) == maxChoices {
				c.tooMany = true
				return found
			}
			seen[f] = true
			found = append(found, f)
		}
	}
	return found
}

// base returns what the first steps of a reference stand for, and how many
// these are: the value of a variable or local whose members are wanted, or
// every element a loop goes through.
func (c *chooser) base(e *hclsyntax.ScopeTraversalExpr) (base []hclsyntax.Expression, used int) {
	if loop, ok := c.r.iterators[e.Traversal.RootName()]; ok && len(e.Traversal) >= loop.steps {
		if key, _ := stepKey(e.Traversal[loop.steps-1]); loop.steps == 2 && key != "value" {
			return nil, 0
		}
		var elements []hclsyntax.Expression
		for _, collection := range c.expand(loop.collection) {
			elements = append(elements, c.members(collection, "", false)...)
		}
		return c.expandAll(elements), loop.steps
	}
	if isDefined(e.Traversal) && len(e.Traversal) > 2 {
		if def := c.r.definition(render(e.Traversal[:2])); def != nil {
			return c.expand(def), 2
		}
	}
	return nil, 0
}

// steps follows n member selections from every expression of current. at is
// the whole expression; it stays in the list when one of them leads nowhere.
func (c *chooser) steps(at hclsyntax.Expression, current []hclsyntax.Expression, n int, key func(int) (string, bool)) []hclsyntax.Expression {
	lost := false
	for i := range n {
		name, known := key(i)
		var next []hclsyntax.Expression
		for _, from := range current {
			selected := c.members(from, name, known)
			lost = lost || len(selected) == 0
			next = append(next, selected...)
		}
		current = c.expandAll(next)
	}
	if lost || len(current) == 0 {
		current = append(current, at)
	}
	return current
}

// call returns the alternatives of a function that passes its argument
// through; none when it is not such a function.
func (c *chooser) call(e *hclsyntax.FunctionCallExpr) []hclsyntax.Expression {
	if len(e.Args) == 0 {
		return nil
	}
	switch e.Name {
	case "coalesce", "try":
		return c.expandAll(e.Args)
	case "lookup":
		return c.lookup(e)
	case "element", "one":
		return c.expandAll(c.members(e.Args[0], "", false))
	case "tostring", "trimspace", "chomp", "lower", "sensitive", "nonsensitive", "toset", "tolist", "tomap":
		return c.expand(e.Args[0])
	}
	return nil
}

// lookup returns the default of a lookup() and the member with its key, of every
// object that the first argument can be; all members when the key is not
// written there. The call itself is part of the list when it can give more.
func (c *chooser) lookup(e *hclsyntax.FunctionCallExpr) []hclsyntax.Expression {
	if len(e.Args) < 2 {
		return nil
	}
	key := c.r.text(e.Args[1])
	isWritten := key.why == "" && len(e.Args[1].Variables()) == 0
	var values []hclsyntax.Expression
	isOpen := false
	for _, from := range c.expand(e.Args[0]) {
		found := c.members(from, key.value, isWritten)
		values = append(values, found...)
		o, _ := c.r.object(from)
		isOpen = isOpen || len(found) == 0 && (o == nil || o.open != "")
	}
	values = c.expandAll(append(values, e.Args[2:]...))
	if isOpen {
		values = append(values, e)
	}
	return values
}

// members returns one member of a collection, or all when the key is unknown.
func (c *chooser) members(expr hclsyntax.Expression, key string, known bool) []hclsyntax.Expression {
	if tuple, ok := c.r.reduce(expr).expr.(*hclsyntax.TupleConsExpr); ok {
		if !known {
			return tuple.Exprs
		}
		if i, ok := index(key); ok && i < len(tuple.Exprs) {
			return tuple.Exprs[i : i+1]
		}
		return nil
	}
	o, _ := c.r.object(expr)
	if o == nil {
		return nil
	}
	if known {
		if e, ok := o.entries[key]; ok {
			return []hclsyntax.Expression{e.expr}
		}
		return nil
	}
	found := make([]hclsyntax.Expression, 0, len(o.names))
	for _, name := range o.names {
		found = append(found, o.entries[name].expr)
	}
	return found
}
