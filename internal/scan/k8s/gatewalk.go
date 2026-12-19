// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"cmp"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/gates"
	"github.com/alexremn/fleet-bom/internal/model"
)

// How a gate was set, for Component.Via.
const (
	viaFlag     = "--feature-gates flag"
	viaMap      = "featureGates map"
	viaArgument = "feature-gates argument"
)

const noteTemplatedGates = "feature gate list is templated"

// templatedGates finds a flag or key whose list holds a placeholder.
var templatedGates = regexp.MustCompile(`(?:feature[-_]gates|featureGates)["']?[\s:=]*[^\s]*?` + model.Unknown)

func isGateKey(key string) bool {
	name := strings.TrimLeft(key, "-")
	return key == "featureGates" || name == "feature-gates" || name == "feature_gates"
}

// gateArguments reads a list as the arguments of a command.
func (d *document) gateArguments(list *yaml.Node) {
	items := make([]*yaml.Node, len(list.Content))
	args := make([]string, len(list.Content))
	inBlocks := map[*yaml.Node]map[string]bool{}
	for i, item := range list.Content {
		items[i] = follow(item)
		if items[i].Kind != yaml.ScalarNode {
			continue
		}
		args[i] = items[i].Value
		if items[i].Style&yaml.LiteralStyle != 0 {
			inBlocks[items[i]] = map[string]bool{} // gates whose line within the block is known
			for _, g := range d.gateText(items[i]) {
				inBlocks[items[i]][g.Name] = true
			}
			continue
		}
		follows := i > 0 && isGateKey(args[i-1]) && strings.Contains(args[i], model.Unknown)
		if follows || templatedGates.MatchString(args[i]) {
			d.note(d.offset(items[i]), noteTemplatedGates)
		}
	}
	var located *yaml.Node
	var offsets map[string]int
	var via string
	for _, g := range gates.FromArgs(args) {
		item := items[g.Index]
		if inBlocks[item][g.Name] {
			continue
		}
		if item != located {
			located, offsets, via = item, d.gateOffsets(item), viaOf(item.Value)
		}
		d.gate(g, cmp.Or(offsets[g.Name], d.offset(item)), via)
	}
}

// viaOf tells a flag from a configuration file in free text. The item after
// the flag names neither.
func viaOf(content string) string {
	isFlag := strings.Contains(content, "feature-gates") || strings.Contains(content, "feature_gates")
	if strings.Contains(content, "featureGates") && !isFlag {
		return viaMap
	}
	return viaFlag
}

// gateText reads a scalar as a script or an embedded configuration file, once.
func (d *document) gateText(n *yaml.Node) []gates.Gate {
	if list, seen := d.scripts[n]; seen {
		return list
	}
	line, counted := 0, 0
	for _, span := range templatedGates.FindAllStringIndex(n.Value, -1) {
		line += strings.Count(n.Value[counted:span[1]], "\n")
		counted = span[1]
		d.note(d.contentOffset(n, line), noteTemplatedGates)
	}
	list, via := gates.FromText(n.Value), viaOf(n.Value)
	d.scripts[n] = list
	for _, g := range list {
		d.gate(g, d.contentOffset(n, g.Index), via)
	}
	return list
}

// gateArgumentPair reads an entry of the kubeadm v1beta4 extraArgs list.
func (d *document) gateArgumentPair(f fields) {
	if name := f.text("name"); name == "featureGates" || !isGateKey(name) {
		return
	}
	for _, value := range f.scalars("value") {
		d.gateList(value)
	}
}

// gateValue reads the value of a featureGates or feature-gates key.
func (d *document) gateValue(n *yaml.Node, p place) {
	if !d.spend(p.depth) {
		return
	}
	switch n.Kind {
	case yaml.ScalarNode:
		d.gateList(n)
	case yaml.SequenceNode:
		for _, item := range n.Content {
			d.gateItem(follow(item), p.below("[]"))
		}
	case yaml.MappingNode:
		for key, value := range pairs(n) {
			d.budget.text(value)
			if !d.spend(p.depth) {
				return
			}
			d.gateEntry(key, value, p)
		}
	}
}

// gateItem reads one item of a gate list: "A=true", "A" or {name: A}.
func (d *document) gateItem(n *yaml.Node, p place) {
	d.visits += len(n.Content)
	d.budget.text(n)
	if !d.spend(p.depth) {
		return
	}
	name, setting := n, ""
	if f := d.fieldsOf(n, p.depth); len(f.scalars("name")) > 0 {
		name, setting = f.scalars("name")[0], cmp.Or(f.text("enabled"), f.text("value"))
	}
	if name.Kind != yaml.ScalarNode || strings.Contains(name.Value, "=") || strings.Contains(name.Value, model.Unknown) {
		d.gateValue(n, p)
		return
	}
	for _, g := range gates.ParseList(name.Value + "=" + setting) {
		d.gate(g, d.offset(name), viaMap)
	}
}

// gateEntry reads one entry of a gate map. A value that is not a scalar can be
// a group of gates (per component) or the settings of one gate.
func (d *document) gateEntry(key, value *yaml.Node, p place) {
	if key.Value == "<<" {
		d.gateValue(value, p.below(key.Value))
		return
	}
	if strings.Contains(key.Value, model.Unknown) {
		d.note(d.offset(key), noteTemplatedGates)
		return
	}
	setting := ""
	if value.Kind == yaml.ScalarNode {
		setting = value.Value
	}
	for _, g := range gates.ParseList(key.Value + "=" + setting) {
		d.gate(g, d.offset(key), viaMap)
	}
	if value.Kind == yaml.MappingNode {
		d.gateValue(value, p.below(key.Value))
	}
}

// gateList reads a scalar that is the list itself: "A=true,B=false".
func (d *document) gateList(n *yaml.Node) {
	if strings.Contains(n.Value, model.Unknown) {
		d.note(d.offset(n), noteTemplatedGates)
	}
	list := gates.ParseList(n.Value)
	if len(list) == 0 {
		d.gateText(n) // the value repeats the flag
	}
	offsets := d.gateOffsets(n)
	for _, g := range list {
		d.gate(g, cmp.Or(offsets[g.Name], d.offset(n)), viaArgument)
	}
}

// gateOffsets finds the lines of a list that is written over several lines.
func (d *document) gateOffsets(n *yaml.Node) map[string]int {
	if n.Style&yaml.LiteralStyle == 0 {
		return nil
	}
	offsets := map[string]int{}
	for i, line := range strings.Split(n.Value, "\n") {
		for _, g := range gates.ParseList(line) {
			if _, seen := offsets[g.Name]; !seen {
				offsets[g.Name] = d.contentOffset(n, i)
			}
		}
	}
	return offsets
}

func (d *document) gate(g gates.Gate, offset int, via string) {
	c := model.NewGate(g.Name, g.Value)
	c.Raw = model.ClipRaw(c.Raw)
	c.Via = via
	source := d.text.restOfLine(offset)
	d.reportAt(c, offset, strings.Contains(source, "{{") && !strings.Contains(source, g.Name))
}
