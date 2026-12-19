// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// maxVisits and maxDepth bound the walk over the documents of one file:
	// aliases can make them exponentially large or endless. A file may always
	// be visited once, which takes at most one visit per byte.
	maxVisits = 200_000
	maxDepth  = 100
	// minText is the length from which reading a text again counts.
	minText = 256
)

// budget counts the nodes visited in one file.
type budget struct {
	visits, limit int
	read          map[*yaml.Node]bool // texts of minText bytes and more
	exceeded      bool                // in the current document
}

// newBudget returns the budget for a file of a number of bytes.
func newBudget(size int) *budget {
	return &budget{limit: maxVisits + size, read: map[*yaml.Node]bool{}}
}

// isSpent reports whether nothing more of the file may be visited.
func (b *budget) isSpent() bool { return b.visits > b.limit }

// spend reports whether one more node may be visited at the given depth.
func (b *budget) spend(depth int) bool {
	b.visits++
	if b.isSpent() || depth > maxDepth {
		b.exceeded = true
		return false
	}
	return true
}

// text counts a long text that aliases make us read again.
func (b *budget) text(n *yaml.Node) {
	if n.Kind != yaml.ScalarNode || len(n.Value) < minText {
		return
	}
	if b.read[n] {
		b.visits += len(n.Value) / 8 // reading eight bytes costs about a visit
	}
	b.read[n] = true
}

// fields holds the values of a mapping by key. A key can have several values:
// both branches of a template condition are kept.
type fields map[string][]*yaml.Node

// fieldsOf reads a mapping and the mappings it merges with "<<". Aliases are
// followed. Anything but a mapping has no fields.
func (b *budget) fieldsOf(n *yaml.Node, depth int) fields {
	all := fields{}
	if n == nil || n.Kind != yaml.MappingNode {
		return all
	}
	var merged []*yaml.Node
	for key, value := range pairs(n) {
		b.text(key)
		b.text(value)
		if key.Value != "<<" {
			all[key.Value] = append(all[key.Value], value)
			continue
		}
		if value.Kind == yaml.SequenceNode {
			merged = append(merged, value.Content...)
		} else {
			merged = append(merged, value)
		}
	}
	for _, m := range merged {
		if !b.spend(depth) {
			return all
		}
		inherited := b.fieldsOf(follow(m), depth+1)
		b.visits += len(inherited)
		for key, values := range inherited {
			if _, isSet := all[key]; !isSet {
				all[key] = values
			}
		}
	}
	return all
}

// first returns the first value of a key, or nil.
func (f fields) first(key string) *yaml.Node {
	if values := f[key]; len(values) > 0 {
		return values[0]
	}
	return nil
}

// scalars returns the values of a key that are scalars with content.
func (f fields) scalars(key string) []*yaml.Node {
	var found []*yaml.Node
	for _, value := range f[key] {
		if hasText(value) {
			found = append(found, value)
		}
	}
	return found
}

// firstText returns the first scalar with content of a key, or nil.
func (f fields) firstText(key string) *yaml.Node {
	for _, value := range f[key] {
		if hasText(value) {
			return value
		}
	}
	return nil
}

// text returns the first scalar value of a key, or "".
func (f fields) text(key string) string {
	if value := f.firstText(key); value != nil {
		return value.Value
	}
	return ""
}

// hasEmpty reports whether a key is there with an empty or null value.
func (f fields) hasEmpty(key string) bool {
	value := f.first(key)
	return value != nil && value.Kind == yaml.ScalarNode && !hasText(value)
}

// pairs iterates over the keys and values of a mapping, aliases followed.
func pairs(n *yaml.Node) func(yield func(key, value *yaml.Node) bool) {
	return func(yield func(key, value *yaml.Node) bool) {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if !yield(follow(n.Content[i]), follow(n.Content[i+1])) {
				return
			}
		}
	}
}

// follow returns the anchored node of an alias, and any other node as it is.
func follow(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// hasText reports whether n is a scalar that is neither empty nor null.
func hasText(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag != "!!null" && strings.TrimSpace(n.Value) != ""
}

// product pairs the values of two keys of one mapping. As many of one as of
// the other come from the branches of one condition and belong together.
func (b *budget) product(as, bs []*yaml.Node) [][2]*yaml.Node {
	var result [][2]*yaml.Node
	for i, first := range as {
		for j, second := range bs {
			if len(as) == len(bs) && i != j {
				continue
			}
			b.visits += 9 // a pair costs more than a visit: it becomes a component
			if !b.spend(0) {
				return result
			}
			result = append(result, [2]*yaml.Node{first, second})
		}
	}
	return result
}
