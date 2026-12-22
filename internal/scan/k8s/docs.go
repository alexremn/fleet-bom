// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/gates"
	"github.com/alexremn/fleet-bom/internal/model"
)

// document is one YAML document being walked.
type document struct {
	*extractor
	*budget
	in       *input
	text     *text
	first    int  // line of the text, from 0, where the parsed YAML starts
	indent   int  // columns cut off before parsing
	gates    bool // the file mentions feature gates
	loose    bool // the document is read line by line: there is no structure
	searched map[*yaml.Node]bool
	scripts  map[*yaml.Node][]gates.Gate
	patches  map[*yaml.Node]bool // whether the scalar was read as a patch
}

func (e *extractor) document(in *input, t *text, c chunk) *document {
	in.budget.exceeded = false
	return &document{
		extractor: e, budget: in.budget, in: in, text: t, first: c.first,
		searched: map[*yaml.Node]bool{}, scripts: map[*yaml.Node][]gates.Gate{}, patches: map[*yaml.Node]bool{},
	}
}

// scan reads every document of a text.
func (e *extractor) scan(in *input, t *text) {
	in.budget.limit += len(t.yaml)
	hasGates := mentionsGates(t.yaml)
	code, prefix := model.NoteFallback, "template is read line by line: "
	if in.isStrict {
		code, prefix = model.WarnParse, "invalid YAML, read line by line: "
	} else if in.isRendered {
		prefix = "document is not valid YAML once its template actions are removed, read line by line: "
	}
	for _, c := range t.chunks() {
		if in.budget.isSpent() || e.isFull {
			return // reported when it happened
		}
		d := e.document(in, t, c)
		d.gates = hasGates
		root, err := parseYAML(c.yaml)
		if err != nil {
			if in.isStrict || mentionsAny(c.yaml) {
				d.warnParse(code, c, err, prefix)
			}
			d.readLines(c)
		} else if root != nil {
			d.apis(root, 0)
			d.visit(root, place{})
		}
		if d.exceeded {
			line := t.sourceLine(t.sourceOffset(t.yamlLines[c.first]))
			e.warn(model.WarnParse, in.path, line, "document too large or too deeply aliased")
		}
	}
}

// parseYAML returns the root node of a document, nil when it is empty. Text can
// follow that is not part of it, as in "{a: 1} b". The parser ignores that; here
// it is an error, with the node before it.
func parseYAML(content string) (*yaml.Node, error) {
	var n, rest yaml.Node
	decoder := yaml.NewDecoder(strings.NewReader(content))
	if err := decoder.Decode(&n); errors.Is(err, io.EOF) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var root *yaml.Node
	if len(n.Content) > 0 {
		root = n.Content[0]
	}
	switch err := decoder.Decode(&rest); {
	case errors.Is(err, io.EOF):
		return root, nil
	case err != nil:
		return root, err
	}
	return root, fmt.Errorf("yaml: line %d: text after the end of the document", rest.Line)
}

var yamlErrorLine = regexp.MustCompile(`^yaml: (?:line (\d+): )?`)

// anchorName is the only text of the document that the parser quotes. It can be
// a secret of a values file: "password: *hunter2".
var anchorName = regexp.MustCompile(`anchor '[^']*'`)

// warnParse reports a document that is not valid YAML, at the line the parser
// complains about.
func (d *document) warnParse(code string, c chunk, err error, prefix string) {
	message, line := err.Error(), 1
	if m := yamlErrorLine.FindStringSubmatch(message); m != nil {
		message = message[len(m[0]):]
		if n, err := strconv.Atoi(m[1]); err == nil {
			line = min(max(n, 1), c.end-c.first)
		}
	}
	message = anchorName.ReplaceAllString(message, "anchor")
	offset := d.text.sourceOffset(d.text.yamlLines[c.first+line-1])
	d.warn(code, d.in.path, d.text.sourceLine(offset), prefix+model.ClipRaw(message))
}

// offset returns where a node starts in the source.
func (d *document) offset(n *yaml.Node) int {
	return d.text.sourceOffset(d.text.yamlOffset(d.first+n.Line, d.indent+n.Column))
}

// contentOffset returns where line i, from 0, of a scalar starts in the
// source. Only a literal block keeps its line breaks.
func (d *document) contentOffset(n *yaml.Node, i int) int {
	if n.Style&yaml.LiteralStyle == 0 {
		return d.offset(n)
	}
	line := min(d.first+n.Line+i, len(d.text.yamlLines)-1) // the block starts below the "|"
	content := d.text.yamlLine(line)
	content = content[:min(len(content), maxLine)]
	blank := len(content) - len(strings.TrimLeft(content, " \t"))
	return d.text.sourceOffset(d.text.yamlLines[line] + blank)
}

// written returns the text of a scalar as it stands in the source, and whether
// it holds a template action.
func (d *document) written(n *yaml.Node) (raw string, templated bool) {
	if !d.text.isRendered() {
		return n.Value, false
	}
	offset := d.offset(n)
	if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		offset = d.contentOffset(&yaml.Node{Line: n.Line, Style: yaml.LiteralStyle}, 0)
	}
	raw = d.text.restOfLine(offset)
	if d.text.outer != nil { // the string that holds the text can be on one line
		raw, _, _ = strings.Cut(raw, `\n`)
		raw = strings.ReplaceAll(raw, `\"`, `"`)
	}
	templated = strings.Contains(raw, "{{")
	if !templated && strings.Contains(raw, n.Value) {
		return n.Value, false
	}
	return scalarText(raw), templated // what continues on other lines can hold a value
}

// scalarText cuts the scalar at the start of a line of a template: without
// its quotes and without a comment, both of which can occur inside actions.
func scalarText(line string) string {
	if line = strings.TrimSpace(line); line == "" {
		return ""
	}
	line = line[:min(len(line), maxReference)]
	quote := line[0]
	isQuoted := quote == '"' || quote == '\''
	for i := 1; i < len(line); i++ {
		switch {
		case strings.HasPrefix(line[i-1:], "{{"):
			length := strings.Index(line[i:], "}}")
			if length < 0 {
				return line
			}
			i += length + 1
		case isQuoted && line[i] == quote:
			return line[1:i]
		case !isQuoted && line[i] == '#' && line[i-1] == ' ':
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

// report adds a component found at a node.
func (d *document) report(c model.Component, n *yaml.Node, templated bool) {
	d.reportAt(c, d.offset(n), templated)
}

func (d *document) reportAt(c model.Component, offset int, templated bool) {
	c.Source, c.File, c.Line = d.in.source, d.in.path, d.text.sourceLine(offset)
	if len(d.found) >= model.MaxComponents {
		d.full(d.in.path)
		return
	}
	d.found = append(d.found, found{c, d.in, templated})
}

// note records a reference that cannot be resolved statically.
func (d *document) note(offset int, message string) {
	d.warn(model.NoteUnresolved, d.in.path, d.text.sourceLine(offset), message)
}
