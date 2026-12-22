// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"cmp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/gates"
	"github.com/alexremn/fleet-bom/internal/model"
)

// lineReader reads a document that is not valid YAML. Every line is parsed on
// its own, so only what spans several lines is lost; feature gates, a list of
// arguments, and apiVersion with its kind are put together again.
type lineReader struct {
	*document
	chunk     chunk
	arguments []*yaml.Node // scalar list items on consecutive lines
	headers   []header
}

// header is an apiVersion or kind line.
type header struct {
	isKind    bool
	indent    int
	value     string
	raw       string
	offset    int
	templated bool
}

// readLines is the fallback for a document that does not parse.
func (d *document) readLines(c chunk) {
	d.loose = true
	r := lineReader{document: d, chunk: c}
	holdsFiles := r.isConfigOnly()
	hasGates := d.gates
	before := len(d.found)
	for i := c.first; i < c.end; i++ {
		r.readLine(i, place{data: holdsFiles})
	}
	r.endArguments()
	d.first, d.indent = c.first, 0
	if hasGates {
		r.readGateBlocks(before)
	}
	r.reportHeaders()
}

// isConfigOnly reports whether every kind in the document is a ConfigMap or a
// Secret, whose content is not a manifest.
func (r *lineReader) isConfigOnly() bool {
	isConfig := false
	for i := r.chunk.first; i < r.chunk.end; i++ {
		kind, isKind := strings.CutPrefix(r.text.yamlLine(i), "kind:")
		if !isKind {
			continue
		}
		if isConfig = isConfigKind(strings.Trim(kind, ` "'`)); !isConfig {
			return false
		}
	}
	return isConfig
}

func (r *lineReader) readLine(i int, p place) {
	line := r.text.yamlLine(i)
	if !isContent(line) {
		return
	}
	content := strings.TrimLeft(line, " \t")
	if !mentionsAny(content) && !strings.Contains(content, "kind") && (!r.gates || content[0] != '-') {
		r.endArguments()
		return
	}
	r.first, r.indent = i, len(line)-len(content)
	root, err := parseYAML(content)
	if err != nil || root == nil {
		// With a root, only what follows it is not read.
		if imageKey.MatchString(content) && !p.data {
			offset := r.text.sourceOffset(r.text.yamlLines[i] + r.indent)
			r.note(offset, "line cannot be read: "+model.ClipReference(r.text.quote(offset, content)))
		}
	}
	if root == nil {
		r.endArguments()
		return
	}
	if root.Kind == yaml.SequenceNode && len(root.Content) == 1 && root.Content[0].Kind == yaml.ScalarNode {
		argument := *root.Content[0]
		argument.Line += i - r.chunk.first
		argument.Column += r.indent
		r.arguments = append(r.arguments, &argument)
		return
	}
	r.endArguments()
	r.addHeaders(root)
	r.visit(root, p)
}

// endArguments reads the list items collected so far as one list.
func (r *lineReader) endArguments() {
	if r.gates && len(r.arguments) > 0 {
		r.first, r.indent = r.chunk.first, 0
		r.gateArguments(&yaml.Node{Kind: yaml.SequenceNode, Content: r.arguments})
	}
	r.arguments = nil
}

// readGateBlocks finds gate maps and scripts that span lines. The gates found
// on single lines, since component number before, are not repeated.
func (r *lineReader) readGateBlocks(before int) {
	type gate struct {
		line int
		name string
	}
	seen := map[gate]bool{}
	for _, f := range r.found[before:] {
		seen[gate{f.Line, f.Name}] = true
	}
	line, via := -1, ""
	for _, g := range gates.FromText(r.chunk.yaml) {
		offset := r.text.sourceOffset(r.text.yamlLines[r.chunk.first+g.Index])
		if !seen[gate{r.text.sourceLine(offset), g.Name}] {
			if g.Index != line {
				line, via = g.Index, viaOf(r.text.yamlLine(r.chunk.first+g.Index))
			}
			r.gate(g, offset, via)
		}
	}
}

func (r *lineReader) addHeaders(root *yaml.Node) {
	if root.Kind == yaml.SequenceNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	if root.Kind != yaml.MappingNode {
		return
	}
	for key, value := range pairs(root) {
		if (key.Value == "apiVersion" || key.Value == "kind") && hasText(value) {
			raw, templated := r.written(value)
			r.headers = append(r.headers, header{
				key.Value == "kind", r.indent + key.Column, value.Value, raw, r.offset(value), templated,
			})
		}
	}
}

// reportHeaders pairs every apiVersion with the next kind at its indentation,
// or with the one before it. References deeper in the document, such as an
// ownerReference, are not the document's own.
func (r *lineReader) reportHeaders() {
	if len(r.headers) == 0 {
		return
	}
	outermost := slices.MinFunc(r.headers, func(a, b header) int { return cmp.Compare(a.indent, b.indent) }).indent
	var own []header
	for _, h := range r.headers {
		if h.indent == outermost {
			own = append(own, h)
		}
	}
	kinds := make([]header, len(own)) // the kind that goes with each header
	for i, h := range own {
		if h.isKind {
			kinds[i] = h
		} else if i > 0 {
			kinds[i] = kinds[i-1]
		}
	}
	var next header
	for i := len(own) - 1; i >= 0; i-- {
		if own[i].isKind {
			next = own[i]
		} else if kind := cmp.Or(next, kinds[i]); kind.isKind {
			r.api(own[i].value, kind.value, own[i].raw, kind.raw, own[i].offset, own[i].templated)
		}
	}
}
