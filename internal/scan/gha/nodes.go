// SPDX-License-Identifier: Apache-2.0

package gha

import "go.yaml.in/yaml/v3"

// Limits of the walk. yaml.Node keeps aliases as references, so a small file
// can stand for a document of any size, or for one that contains itself.
const (
	maxVisits = 200_000
	maxDepth  = 100

	// bytesPerVisit makes a long scalar cost more than a short one.
	bytesPerVisit = 100

	nullTag  = "!!null"
	mergeTag = "!!merge"
)

type pair struct{ key, value *yaml.Node }

// spend takes visits from the budget and reports whether there were enough.
func (f *file) spend(visits int) bool {
	f.budget -= visits
	if f.budget < 0 {
		f.exhausted = true
	}
	return f.budget >= 0
}

// deref follows an alias to its anchor. An anchor is never an alias itself.
func deref(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// pairs returns the entries of a mapping; nil for any other node.
func (f *file) pairs(n *yaml.Node) []pair { return f.merged(n, 0) }

// merged returns the entries of a mapping, then those that its merge keys add.
func (f *file) merged(n *yaml.Node, depth int) []pair {
	n = deref(n)
	if n == nil || n.Kind != yaml.MappingNode || !f.spend(1+len(n.Content)/2) {
		return nil
	}
	if depth > maxDepth {
		f.exhausted = true
		return nil
	}
	var entries []pair
	var sources []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := deref(n.Content[i]), deref(n.Content[i+1])
		switch {
		case key.ShortTag() != mergeTag:
			entries = append(entries, pair{key, value})
		case value.Kind == yaml.SequenceNode:
			sources = append(sources, value.Content...)
		default:
			sources = append(sources, value)
		}
	}
	if len(sources) == 0 {
		return entries
	}
	known := map[string]bool{}
	for _, e := range entries {
		known[e.key.Value] = true
	}
	for _, source := range sources {
		for _, e := range f.merged(source, depth+1) {
			if !known[e.key.Value] {
				known[e.key.Value] = true
				entries = append(entries, e)
			}
		}
	}
	return entries
}

// get returns the value of a key, nil when there is none.
func (f *file) get(n *yaml.Node, key string) *yaml.Node {
	for _, e := range f.pairs(n) {
		if e.key.Value == key {
			return e.value
		}
	}
	return nil
}

// items returns the elements of a sequence; nil for any other node.
func (f *file) items(n *yaml.Node) []*yaml.Node {
	n = deref(n)
	if n == nil || n.Kind != yaml.SequenceNode || !f.spend(1+len(n.Content)) {
		return nil
	}
	items := make([]*yaml.Node, len(n.Content))
	for i, item := range n.Content {
		items[i] = deref(item)
	}
	return items
}
