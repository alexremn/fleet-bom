// SPDX-License-Identifier: Apache-2.0

package gha

import "go.yaml.in/yaml/v3"

// later puts off work until every file of the repository has been walked.
func (f *file) later(emit func()) { f.deferred = append(f.deferred, emit) }

// workflow reads .github/workflows/*.yml.
func (f *file) workflow(root *yaml.Node) {
	on := f.get(root, "on")
	s := scope{
		path: f.path,
		envs: []*yaml.Node{f.get(root, "env")},
		inputs: []declarations{
			{node: f.get(f.get(on, "workflow_call"), "inputs")},
			{node: f.get(f.get(on, "workflow_dispatch"), "inputs"), byHand: true},
		},
	}
	for _, job := range f.pairs(f.get(root, "jobs")) {
		f.job(job.value, s)
	}
}

func (f *file) job(job *yaml.Node, s scope) {
	s.matrix = f.get(f.get(job, "strategy"), "matrix")
	s = s.withEnv(f.get(job, "env"))

	images := []*yaml.Node{f.get(job, "container")}
	services := f.get(job, "services")
	if services != nil && services.Kind == yaml.ScalarNode {
		images = append(images, services) // an expression, or nothing
	}
	for _, service := range f.pairs(services) {
		images = append(images, service.value)
	}
	f.later(func() {
		for _, image := range images {
			f.container(image, s)
		}
	})
	f.call(job, s)
	f.steps(f.get(job, "steps"), s, 0)
}

// action reads action.yml. A file of another tool with that name has no "runs".
func (f *file) action(root *yaml.Node) {
	s := scope{path: f.path, inputs: []declarations{{node: f.get(root, "inputs")}}}
	runs := f.get(root, "runs")
	using, image := f.get(runs, "using"), f.get(runs, "image")
	f.later(func() {
		f.using(using, s)
		f.actionImage(image, s)
	})
	f.steps(f.get(runs, "steps"), s, 0)
}

func (f *file) steps(steps *yaml.Node, s scope, depth int) {
	if depth > maxDepth {
		f.exhausted = true
		return
	}
	for _, step := range f.items(steps) {
		inner := s.withEnv(f.get(step, "env"))
		f.call(step, inner)
		f.steps(f.get(step, "parallel"), inner, depth+1) // a group of steps
	}
}

// call reads the "uses" and "with" of a step, or of a job that calls a
// reusable workflow.
func (f *file) call(node *yaml.Node, s scope) {
	uses, with := f.get(node, "uses"), f.get(node, "with")
	if uses == nil && with == nil {
		return
	}
	f.calls.add(uses, call{with: with, s: s})
	f.later(func() {
		f.uses(uses, s)
		f.with(with, s)
	})
}
