// SPDX-License-Identifier: Apache-2.0

package gha

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// maxJobs bounds the multiplied matrix. GitHub runs at most 256 jobs of one,
// counted after "exclude".
const maxJobs = 1024

// combination is one job of a matrix.
type combination struct {
	// values holds the keys in lower case. A key has several nodes when
	// "include" repeats the value of a list: they are equal.
	values    map[string][]*yaml.Node
	isProduct bool // one of several multiplied lists, not spelled out
	isOpen    bool // a key that is not in values may have one
	line      int  // of the expression that makes it open, 0 when there is none
}

// matrixValues returns the value of a key path in every job of the matrix, or
// in the one that w has decided on.
func (f *file) matrixValues(path []string, s scope, w world, unknown literal) []outcome {
	jobs := []*combination{w.job}
	if w.job == nil {
		jobs = f.combinations(s.matrix, strings.ToLower(path[0]))
	}
	var found []outcome
	for _, job := range jobs {
		if !f.spend(1) {
			break
		}
		var values []literal
		for _, n := range job.values[strings.ToLower(path[0])] {
			values = append(values, f.nested(n, path[1:], unknown)...)
		}
		switch {
		case len(values) > 0:
		case job.isOpen:
			v := unknown
			if job.line > 0 {
				v.line = job.line
			}
			values = []literal{v}
		default:
			values = []literal{{absent: true}}
		}
		for _, v := range values {
			found = append(found, outcome{v, world{job: job, run: w.run}})
		}
	}
	return found
}

// nested follows a path of keys. An object without the key has no value; a
// node that is not an object is an expression, which may have one.
func (f *file) nested(n *yaml.Node, path []string, unknown literal) []literal {
	switch {
	case len(path) == 0:
		return f.declared(n, unknown)
	case n.ShortTag() == nullTag:
		return []literal{{absent: true}}
	case n.Kind != yaml.MappingNode:
		unknown.line = n.Line
		return []literal{unknown}
	}
	if value := f.lookupFold(n, path[0]); value != nil {
		return f.nested(value, path[1:], unknown)
	}
	return []literal{{absent: true}}
}

// lookupFold is get for names that GitHub compares without case.
func (f *file) lookupFold(n *yaml.Node, name string) *yaml.Node {
	for _, e := range f.pairs(n) {
		if strings.EqualFold(e.key.Value, name) {
			return e.value
		}
	}
	return nil
}

// combinations returns the jobs of a matrix, none when it is not a mapping.
// When it is too large to multiply, the values of key are listed, and what
// the other keys have next to them is unknown.
func (f *file) combinations(matrix *yaml.Node, key string) []*combination {
	if matrix == nil || matrix.Kind != yaml.MappingNode {
		return nil
	}
	jobs, isBuilt := f.calls.matrices[matrix]
	if !isBuilt {
		jobs = f.multiply(matrix)
		if f.budget >= 0 {
			f.calls.matrices[matrix] = jobs
		}
	}
	if jobs != nil {
		return jobs
	}
	for _, value := range f.elements(f.lookupFold(matrix, key)) {
		jobs = append(jobs, &combination{values: map[string][]*yaml.Node{key: {value}}, isProduct: true, isOpen: true})
	}
	for _, entry := range f.elements(f.get(matrix, "include")) {
		if job := f.included(entry); job != nil {
			job.isOpen = true
			jobs = append(jobs, job)
		}
	}
	return jobs
}

// axis is a key of the matrix with its list.
type axis struct {
	key    string
	values []*yaml.Node
}

// multiply builds the jobs as GitHub does: every combination of the lists,
// without those that "exclude" names, then "include". It returns nil when
// there are more than maxJobs.
func (f *file) multiply(matrix *yaml.Node) []*combination {
	var axes []axis
	size := 1
	for _, e := range f.pairs(matrix) {
		if e.key.Value == "include" || e.key.Value == "exclude" {
			continue
		}
		if values := f.elements(e.value); len(values) > 0 {
			axes = append(axes, axis{strings.ToLower(e.key.Value), values})
			if size *= len(values); size > maxJobs {
				return nil
			}
		}
	}

	jobs := []*combination{}
	if len(axes) > 0 {
		jobs = append(jobs, &combination{isProduct: len(axes) > 1})
	}
	for _, a := range axes {
		next := make([]*combination, 0, len(jobs)*len(a.values))
		for _, job := range jobs {
			for _, value := range a.values {
				if !f.spend(1) {
					return next
				}
				next = append(next, job.with(a.key, value))
			}
		}
		jobs = next
	}
	return f.include(matrix, axes, f.exclude(matrix, jobs))
}

// with returns a copy of the combination that has one more key.
func (c *combination) with(key string, value *yaml.Node) *combination {
	extended := *c
	extended.values = map[string][]*yaml.Node{key: {value}}
	for k, v := range c.values {
		extended.values[k] = v
	}
	return &extended
}

// exclude removes the combinations that have every value of an entry.
func (f *file) exclude(matrix *yaml.Node, jobs []*combination) []*combination {
	for _, entry := range f.elements(f.get(matrix, "exclude")) {
		filter := f.pairs(entry)
		if len(filter) == 0 {
			continue
		}
		kept := jobs[:0]
		for _, job := range jobs {
			if !f.hasAll(job, filter) {
				kept = append(kept, job)
			}
		}
		jobs = kept
	}
	return jobs
}

func (f *file) hasAll(job *combination, filter []pair) bool {
	if !f.spend(1) {
		return false
	}
	for _, e := range filter {
		values := job.values[strings.ToLower(e.key.Value)]
		if len(values) == 0 || !f.isSame(values[0], e.value, 0) {
			return false
		}
	}
	return true
}

// include adds the keys of an entry to every combination of the lists whose
// own values it does not change. An entry that fits none is a job of its own.
func (f *file) include(matrix *yaml.Node, axes []axis, jobs []*combination) []*combination {
	isAxis := map[string]bool{}
	for _, a := range axes {
		isAxis[a.key] = true
	}
	multiplied := len(jobs)
	for _, node := range f.elements(f.get(matrix, "include")) {
		entry := f.included(node)
		if entry == nil {
			continue
		}
		var fixed []pair
		for _, e := range f.pairs(node) {
			if isAxis[strings.ToLower(e.key.Value)] {
				fixed = append(fixed, e)
			}
		}
		isAdded := false
		for _, job := range jobs[:multiplied] {
			if entry.isOpen || !f.hasAll(job, fixed) {
				continue
			}
			isAdded = true
			for key, values := range entry.values {
				if isAxis[key] {
					values = append(slices.Clip(job.values[key]), values...)
				}
				job.values[key] = values
			}
		}
		if !isAdded {
			jobs = append(jobs, entry)
		}
	}
	return jobs
}

// included reads one entry of "include". An expression may add any key.
func (f *file) included(entry *yaml.Node) *combination {
	if entry.ShortTag() == nullTag {
		return nil
	}
	if entry.Kind != yaml.MappingNode {
		return &combination{isOpen: true, line: entry.Line}
	}
	job := &combination{values: map[string][]*yaml.Node{}}
	for _, e := range f.pairs(entry) {
		job.values[strings.ToLower(e.key.Value)] = []*yaml.Node{e.value}
	}
	return job
}

// isSame compares two values of a matrix. Only values that are certainly
// equal are: "26" may differ from 26, and nothing is known of an expression.
func (f *file) isSame(a, b *yaml.Node, depth int) bool {
	a, b = deref(a), deref(b)
	if depth > maxDepth || !f.spend(1) || a.Kind != b.Kind || a.ShortTag() != b.ShortTag() ||
		a.Value != b.Value || len(a.Content) != len(b.Content) || strings.Contains(a.Value, exprOpen) {
		return false
	}
	for i := range a.Content {
		if !f.isSame(a.Content[i], b.Content[i], depth+1) {
			return false
		}
	}
	return true
}

// elements returns the items of a list; another node counts as its only item.
func (f *file) elements(n *yaml.Node) []*yaml.Node {
	switch {
	case n == nil:
		return nil
	case n.Kind == yaml.SequenceNode:
		return f.items(n)
	}
	return []*yaml.Node{n}
}
