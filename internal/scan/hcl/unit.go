// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"maps"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// unit is one module with everything its variable sets share.
type unit struct {
	files  []file
	defs   definitions
	sets   []variableSet
	src    map[string][]byte
	seen   map[componentKey]bool
	budget *int
	deps   *dependencies

	outside       *outside
	variableFiles map[string]bool
}

func newUnit(files, varFiles []file, inserted *outside, budget *int) *unit {
	u := &unit{outside: inserted, files: files, src: map[string][]byte{}, seen: map[componentKey]bool{}, budget: budget}
	u.defs, u.sets = variableSets(files, varFiles)
	for _, f := range slices.Concat(files, varFiles) {
		u.src[f.path] = f.src
	}
	u.variableFiles = map[string]bool{}
	for _, f := range varFiles {
		u.variableFiles[f.path] = true
	}
	return u
}

func (u *unit) extraction(set variableSet) *extraction {
	x := &extraction{
		resolver: newResolver(u.defs, set.overrides, u.src, u.outside, u.budget),
		files:    u.files, varFile: set.name, seen: u.seen, written: map[hclsyntax.Expression]bool{},
		visited: map[nestedVisit]bool{}, readAsCode: map[*hclsyntax.TemplateExpr]bool{},
	}
	x.variableFiles = u.variableFiles
	x.modules = &imageWalk{x: x, seen: map[hclsyntax.Expression]bool{}, inputs: true}
	for i, notes := range []bool{false, true} {
		x.anywhere[i] = &imageWalk{x: x, seen: map[hclsyntax.Expression]bool{}, notes: notes}
	}
	return x
}

// dependencies says which parts of a module refer to a variable or local.
type dependencies struct {
	blocks []fileBlock
	usedIn map[string][]int    // indexes of blocks, by "var.name" or "local.name"
	locals map[string][]string // locals that refer to a variable or local
}

type fileBlock struct {
	file  file
	block *hclsyntax.Block
}

func (u *unit) dependencies() *dependencies {
	if u.deps != nil {
		return u.deps
	}
	d := &dependencies{usedIn: map[string][]int{}, locals: map[string][]string{}}
	for _, f := range u.files {
		for _, block := range f.body.Blocks {
			for name := range referredTo(block.Body) {
				d.usedIn[name] = append(d.usedIn[name], len(d.blocks))
			}
			d.blocks = append(d.blocks, fileBlock{f, block})
		}
	}
	for _, local := range slices.Sorted(maps.Keys(u.defs)) {
		for name := range referredTo(u.defs[local]) {
			d.locals[name] = append(d.locals[name], local)
		}
	}
	u.deps = d
	return d
}

// referredTo returns the variables and locals used anywhere in a node.
func referredTo(node hclsyntax.Node) map[string]bool {
	names := map[string]bool{}
	_ = hclsyntax.VisitAll(node, func(n hclsyntax.Node) hcl.Diagnostics {
		if e, ok := n.(*hclsyntax.ScopeTraversalExpr); ok && isDefined(e.Traversal) {
			names[render(e.Traversal[:2])] = true
		}
		return nil
	})
	return names
}

// affectedBy returns the indexes of the blocks that a change of the given
// variables can reach, directly or through locals, in order.
func (d *dependencies) affectedBy(changed definitions, spend func(int) bool) []int {
	queue := slices.Sorted(maps.Keys(changed))
	reached := map[string]bool{}
	found := map[int]bool{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if reached[name] {
			continue
		}
		reached[name] = true
		if !spend(1 + len(d.usedIn[name])) {
			break
		}
		for _, i := range d.usedIn[name] {
			found[i] = true
		}
		queue = append(queue, d.locals[name]...)
	}
	return slices.Sorted(maps.Keys(found))
}
