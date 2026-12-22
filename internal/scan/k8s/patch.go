// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Kustomize, Argo CD, Flux and others change manifests with patches. A patch is
// a part of a manifest (strategic merge) or a list of operations (JSON 6902):
//
//	- {op: replace, path: /spec/template/spec/containers/0/image, value: node:26.1.0}
//
// Either stands in a file of its own or, mostly as a string, below a key such as
// "patch", "patchesStrategicMerge", "templatePatch" or "jsonOp".

// maxPatches is how deep a patch may stand in another one: each level is parsed
// again.
const maxPatches = 3

var (
	// setsValue and patchedImage find an operation that names an image only in its
	// path. The quotes are escaped where JSON stands in a string.
	setsValue    = regexp.MustCompile(`(?:^|[^A-Za-z])op\\?["']?\s*:\s*\\?["']?(?:add|replace)\b`)
	patchedImage = regexp.MustCompile(`(?:^|[^A-Za-z])path\\?["']?[ \t]*:\s*(?:[>|][-+\d]*\s+)?\\?["']?/[^\s"']*(?i:image|repo)`)
	// properties are the tag and the anchor before a value, with comments.
	properties = regexp.MustCompile(`^(?:[!&]\S*|#[^\n]*|\s+)*`)
	hexEscape  = regexp.MustCompile(`^\\(?:x[\da-fA-F]{2}|u[\da-fA-F]{4}|U[\da-fA-F]{8})`)

	// blankEscape is an escape that stands for white space, or for nothing at the
	// end of a line.
	blankEscape = regexp.MustCompile(`^\\(?:[ntr \t\r\n]|(?:x|u00|U000000)(?:20|09|0[aAdD]))`)
)

func mentionsPatch(src string) bool {
	return setsValue.MatchString(src) && patchedImage.MatchString(src)
}

func isPatchKey(key string) bool {
	return strings.HasPrefix(key, "patch") || strings.Contains(key, "Patch") || key == "jsonOp"
}

// patch reads a scalar that holds a patch. It reports whether it did: a file
// name, for example, is none.
func (d *document) patch(n *yaml.Node, p place) bool {
	if p.data || n.Kind != yaml.ScalarNode || !isPatchKey(p.key()) || !d.spend(p.depth) {
		return false
	}
	isRead, seen := d.patches[n]
	if !seen {
		isRead = d.readPatch(n, p)
		d.patches[n] = isRead
	}
	return isRead
}

func (d *document) readPatch(n *yaml.Node, p place) bool {
	// "image: {{ .a }}" can be valid YAML by chance.
	isTemplate := !d.text.isRendered() && strings.Contains(n.Value, "{{") && templateMark.MatchString(n.Value)
	if isTemplate || d.text.level() >= maxPatches {
		d.unreadPatch(n, p)
		return false
	}
	t := d.innerText(n)
	chunks := t.chunks()
	roots := make([]*yaml.Node, len(chunks))
	for i, c := range chunks {
		root, err := parseYAML(c.yaml)
		if err != nil {
			d.unreadPatch(n, p)
			return false
		}
		if root != nil && root.Kind == yaml.ScalarNode {
			return false
		}
		roots[i] = root
	}
	d.limit += len(n.Value)
	for i, root := range roots {
		if root != nil {
			inner := *d // shares the budget and what was seen
			inner.text, inner.first, inner.indent, inner.loose = t, chunks[i].first, 0, false
			inner.apis(root, 0)
			inner.visit(root, place{keys: p.keys})
		}
	}
	return len(chunks) > 0
}

// unreadPatch mentions that a patch names an image but cannot be read.
func (d *document) unreadPatch(n *yaml.Node, p place) {
	before := len(d.warnings)
	d.embeddedImages(n, p)
	if len(d.warnings) == before && (imageKey.MatchString(n.Value) || mentionsPatch(n.Value)) {
		d.note(d.offset(n), "image in a patch is not read")
	}
}

// withoutPatches returns a list without the strings that were read as patches.
func (d *document) withoutPatches(list *yaml.Node, p place) *yaml.Node {
	rest := *list
	rest.Content = slices.DeleteFunc(slices.Clone(list.Content), func(item *yaml.Node) bool { return d.patch(follow(item), p) })
	return &rest
}

// operation reads an operation that sets a value as the part of a manifest it
// makes. It reports false for any other mapping.
func (d *document) operation(f fields, p place) bool {
	isItem := p.key() == "[]" && (len(p.keys) == 1 || isPatchKey(p.keys[len(p.keys)-2]))
	if !isItem || !slices.ContainsFunc(f.scalars("op"), func(op *yaml.Node) bool { return op.Value == "add" || op.Value == "replace" }) {
		return false
	}
	isOperation := false
	for _, pair := range d.product(f.scalars("path"), f["value"]) {
		path, value := pair[0], pair[1]
		if keys, ok := strings.CutPrefix(path.Value, "/"); ok {
			isOperation = true
			first, _, _ := strings.Cut(keys, "/")
			d.visit(valueAt(path, keys, value), place{keys: p.keys, depth: p.depth, data: p.data || isDataKey(first)})
		}
	}
	return isOperation
}

// valueAt returns the mappings and lists that lead to a value, at the line of
// the path.
func valueAt(path *yaml.Node, keys string, value *yaml.Node) *yaml.Node {
	for _, key := range slices.Backward(strings.SplitN(keys, "/", maxDepth+1)) {
		if key == "-" || key != "" && strings.Trim(key, "0123456789") == "" {
			value = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{value}}
			continue
		}
		name := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key, Line: path.Line, Column: path.Column}
		value = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{name, value}}
	}
	return value
}

// innerText returns the content of a scalar as a text of its own.
func (d *document) innerText(n *yaml.Node) *text {
	outer := d.text
	start, escape := outer.yamlOffset(d.first+n.Line, d.indent+n.Column), byte(0)
	if d.indent+n.Column > maxLine { // the offset is not that of the scalar, so there is nothing to align
		t := newText(outer.source, outer.sourceLines, n.Value, []segment{{0, start, 0}})
		t.outer, t.hidden = outer, outer.hidden
		return t
	}
	start += len(properties.FindString(outer.yaml[start:]))
	switch {
	case n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		start += len(restOfLine(outer.yaml[start:])) // below the "|"
	case n.Style&yaml.DoubleQuotedStyle != 0:
		escape = '\\'
	case n.Style&yaml.SingleQuotedStyle != 0:
		escape = '\''
	}
	if escape != 0 {
		start++
	}
	t := newText(outer.source, outer.sourceLines, n.Value, align(n.Value, outer.yaml, start, escape))
	t.outer, t.hidden = outer, outer.hidden
	return t
}

// align finds the content of a scalar in the YAML it was parsed from, where it
// has indentation, other line breaks and escapes. Where the two differ in
// another way it ends: what follows is at the last place known.
func align(content, source string, start int, escape byte) []segment {
	segments := []segment{{0, start, 0}}
	last, at := &segments[0], start
	for i := 0; i < len(content); {
		if isBlank(content[i]) {
			i++
			continue
		}
		for at < len(source) {
			length := 0
			if isBlank(source[at]) {
				length = 1
			} else if source[at] == '\\' && escape == '\\' {
				length = len(blankEscape.FindString(source[at:]))
			}
			if length == 0 {
				break
			}
			at += length
		}
		value, length := character(source[min(at, len(source)):], escape)
		if value == "" || !strings.HasPrefix(content[i:], value) {
			break
		}
		if at-last.src != i-last.out {
			segments = append(segments, segment{i, at, 0})
			last = &segments[len(segments)-1]
		}
		i += len(value)
		at += length
		last.n = i - last.out
	}
	return segments
}

// character returns the first character of a string, or the first byte of one,
// and how long it is in the source.
func character(source string, escape byte) (value string, length int) {
	switch {
	case len(source) > 1 && source[0] == escape:
		if code := hexEscape.FindString(source); code != "" {
			n, _ := strconv.ParseInt(code[2:], 16, 32)
			return string(rune(n)), len(code)
		}
		return source[1:2], 2
	case source != "":
		return source[:1], 1
	}
	return "", 0
}

func isBlank(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }
