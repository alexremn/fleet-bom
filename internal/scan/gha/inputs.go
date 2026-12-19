// SPDX-License-Identifier: Apache-2.0

package gha

import (
	"fmt"
	pathpkg "path"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
)

// declarations is one "inputs" mapping.
type declarations struct {
	node   *yaml.Node
	byHand bool // workflow_dispatch: a person fills the inputs in
}

// call is one use of a workflow or an action of the same repository.
type call struct {
	with *yaml.Node
	s    scope
}

// callIndex finds the calls of a file by its path.
type callIndex struct {
	repo     *model.Repo
	byTarget map[string][]call
	matrices map[*yaml.Node][]*combination // the result of multiply
}

func (x *callIndex) add(uses *yaml.Node, c call) {
	if uses == nil || uses.Kind != yaml.ScalarNode {
		return
	}
	if target := x.target(strings.TrimSpace(uses.Value)); target != "" {
		x.byTarget[target] = append(x.byTarget[target], c)
	}
}

// target returns the file that "./path" or "$/path" names, "" if there is none.
func (x *callIndex) target(uses string) string {
	path, sameCommit := strings.CutPrefix(uses, "$/")
	if !sameCommit && !strings.HasPrefix(uses, "./") {
		return ""
	}
	path = pathpkg.Clean(path)
	for _, file := range []string{path, pathpkg.Join(path, "action.yml"), pathpkg.Join(path, "action.yaml")} {
		if x.repo.Has(file) {
			return file
		}
	}
	return ""
}

// run is one way in which a file runs: with the defaults of a declaration, or
// for a call in this repository.
type run struct {
	inputs declarations
	call   *call
	caller world // the world of the call
	// isChained marks a caller that is itself called: what others pass to it
	// is unknown, because the search ends there.
	isChained bool
}

// runs lists the ways in which the file of s runs.
func (f *file) runs(s scope) []*run {
	var runs []*run
	for _, inputs := range s.inputs {
		if inputs.node != nil {
			runs = append(runs, &run{inputs: inputs})
		}
	}
	calls := f.calls.byTarget[s.path]
	if len(s.inputs) == 0 || len(calls) == 0 {
		return runs
	}
	if s.isCaller {
		return append(runs, &run{inputs: s.inputs[0], isChained: true})
	}
	for i := range calls {
		if !f.spend(1) {
			break
		}
		runs = append(runs, &run{inputs: s.inputs[0], call: &calls[i]})
	}
	return runs
}

// inputValues returns what an input can be in every run of the file, or in
// the one that w has decided on.
func (f *file) inputValues(name string, s scope, w world, unknown literal) []outcome {
	runs := []*run{w.run}
	if w.run == nil {
		runs = f.runs(s)
	}
	var found []outcome
	for _, r := range runs {
		if !f.spend(1) {
			break
		}
		switch {
		case r.call != nil:
			if passed := f.passedValues(name, r, w); len(passed) > 0 {
				found = append(found, passed...)
				continue
			}
		case r.isChained && f.isPassed(name, s):
			found = append(found, outcome{unknown, world{w.job, r}})
			continue
		}
		for _, v := range f.defaults(name, s, r, unknown) {
			found = append(found, outcome{v, world{w.job, r}})
		}
	}
	return found
}

// passedValues returns what the call of a run passes for an input, resolved in
// the context of the call; none when it leaves the input out.
func (f *file) passedValues(name string, r *run, w world) []outcome {
	node := f.lookupFold(r.call.with, name)
	if node == nil {
		return nil
	}
	s := r.call.s
	s.isCaller = true
	found := f.outcomes(node, s, r.caller)
	for i := range found {
		found[i].via = fmt.Sprintf("inputs.%s passed by %s:%d", name, s.path, node.Line)
		decided := *r
		decided.caller = found[i].world
		found[i].world = world{w.job, &decided}
	}
	return found
}

func (f *file) isPassed(name string, s scope) bool {
	for _, c := range f.calls.byTarget[s.path] {
		if !f.spend(1) || f.lookupFold(c.with, name) != nil {
			return true
		}
	}
	return false
}

// defaults returns what an input is when nobody passes it: its default, or
// any of the options of a choice. Without these it is unknown, except in a
// run that this repository does not make: there it has no value to report.
func (f *file) defaults(name string, s scope, r *run, unknown literal) []literal {
	declaration := f.lookupFold(r.inputs.node, name)
	if declaration == nil {
		return []literal{{absent: true}}
	}
	nodes := f.items(f.get(declaration, "options"))
	if value := f.get(declaration, "default"); !isBlank(value) {
		nodes = append([]*yaml.Node{value}, nodes...)
	}
	var found []literal
	for _, n := range nodes {
		found = append(found, f.declared(n, unknown)...)
	}
	isMade := r.call != nil || r.isChained || r.inputs.byHand || len(f.calls.byTarget[s.path]) == 0
	if len(found) == 0 && isMade {
		return []literal{unknown}
	}
	return found
}

func isBlank(n *yaml.Node) bool {
	return n == nil || (n.Kind == yaml.ScalarNode && strings.TrimSpace(n.Value) == "")
}
