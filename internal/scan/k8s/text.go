// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"encoding/binary"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// text is YAML text together with the file it was made from. For a plain file
// both are the same; for a template, segments map one to the other.
type text struct {
	source      string
	yaml        string
	segments    []segment // nil when yaml is source
	outer       *text     // the text that holds this one in a string; segments then lead to its YAML
	sourceLines []int     // offset of every line of source
	hidden      []hiddenValue
	yamlLines   []int // offset of every line of yaml, as the YAML parser counts
}

// segment says that n bytes at offset out of the YAML were copied from offset
// src of the source. n is 0 when they were computed from an action at src.
type segment struct{ out, src, n int }

// newText takes the lines of the source, which the texts of one file share.
func newText(source string, sourceLines []int, yaml string, segments []segment) *text {
	return &text{source: source, yaml: yaml, segments: segments, sourceLines: sourceLines, yamlLines: yamlLines(yaml)}
}

// plainText is a file that is YAML as it stands.
func plainText(source string) *text { return newText(source, fileLines(source), source, nil) }

// decode returns the file as UTF-8 without a byte order mark. UTF-16 is what
// "kubectl get -o yaml > file" writes in Windows PowerShell.
func decode(data []byte) string {
	var order binary.ByteOrder
	switch s := string(data[:min(2, len(data))]); s {
	case "\xff\xfe":
		order = binary.LittleEndian
	case "\xfe\xff":
		order = binary.BigEndian
	default:
		return strings.TrimPrefix(string(data), "\ufeff")
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 2; i+1 < len(data); i += 2 {
		units = append(units, order.Uint16(data[i:]))
	}
	return string(utf16.Decode(units))
}

func fileLines(s string) []int {
	starts := []int{0}
	for i := range len(s) {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// yamlLines also splits at a lone CR and at the Unicode line breaks, which the
// YAML parser counts as lines and editors do not.
func yamlLines(s string) []int {
	starts := []int{0}
	for i, r := range s {
		switch r {
		case '\n', '\u0085', '\u2028', '\u2029':
			starts = append(starts, i+utf8.RuneLen(r))
		case '\r':
			if !strings.HasPrefix(s[i+1:], "\n") {
				starts = append(starts, i+1)
			}
		}
	}
	return starts
}

// maxLine is how much of a line is looked at. Generated files have everything
// on one line, and reading it again for every value would take minutes.
const maxLine = 4096

// yamlOffset returns the offset of a position the YAML parser reported, both
// counted from 1, the column in characters.
func (t *text) yamlOffset(line, column int) int {
	offset := t.yamlLines[min(max(line, 1), len(t.yamlLines))-1]
	for column = min(column, maxLine); column > 1 && offset < len(t.yaml) && t.yaml[offset] != '\n'; column-- {
		_, size := utf8.DecodeRuneInString(t.yaml[offset:])
		offset += size
	}
	return offset
}

// isRendered reports whether the YAML was made from a template.
func (t *text) isRendered() bool {
	if t.outer != nil {
		return t.outer.isRendered()
	}
	return t.segments != nil
}

// level returns how many strings the text stands in.
func (t *text) level() int {
	if t.outer != nil {
		return 1 + t.outer.level()
	}
	return 0
}

// sourceOffset maps an offset of the YAML to the source.
func (t *text) sourceOffset(offset int) int {
	if t.outer != nil {
		return t.outer.sourceOffset(t.originOf(offset))
	}
	return t.originOf(offset)
}

// originOf maps an offset of the YAML to the text it was made from.
func (t *text) originOf(offset int) int {
	if t.segments == nil {
		return offset
	}
	i := sort.Search(len(t.segments), func(i int) bool { return t.segments[i].out > offset }) - 1
	if i < 0 {
		return 0
	}
	s := t.segments[i]
	return s.src + min(offset-s.out, s.n)
}

// sourceLine returns the line, from 1, of an offset of the source.
func (t *text) sourceLine(offset int) int {
	return sort.Search(len(t.sourceLines), func(i int) bool { return t.sourceLines[i] > offset })
}

// quote returns the source line at an offset for a message about content, which
// in a template can hold text from a values file.
func (t *text) quote(offset int, content string) string {
	if !t.isRendered() {
		return content
	}
	return strings.TrimSpace(t.restOfLine(t.sourceLines[t.sourceLine(offset)-1]))
}

// restOfLine returns the source from an offset to the end of its line.
func (t *text) restOfLine(offset int) string {
	return restOfLine(t.source[offset:])
}

func restOfLine(s string) string {
	line, _, _ := strings.Cut(s[:min(len(s), maxLine)], "\n")
	return line
}

// lastLine returns the end of a text after its last line break, at most limit
// bytes.
func lastLine(s string, limit int) string {
	s = s[max(0, len(s)-limit):]
	return s[strings.LastIndexByte(s, '\n')+1:]
}

// yamlLine returns line i, from 0, of the YAML without its line break.
func (t *text) yamlLine(i int) string {
	end := len(t.yaml)
	if i+1 < len(t.yamlLines) {
		end = t.yamlLines[i+1]
	}
	return strings.TrimRight(t.yaml[t.yamlLines[i]:end], "\r\n\u0085\u2028\u2029")
}

// chunk is the text of one YAML document.
type chunk struct {
	first, end int // lines of the YAML, from 0
	yaml       string
}

// chunks splits at document markers, so that a broken document does not hide
// the ones after it. A "---" line belongs to its document: content may follow.
func (t *text) chunks() []chunk {
	var chunks []chunk
	first, hasContent := 0, false
	cut := func(end, next int) {
		if hasContent {
			from, to := t.yamlLines[first], len(t.yaml)
			if end < len(t.yamlLines) {
				to = t.yamlLines[end]
			}
			chunks = append(chunks, chunk{first, end, t.yaml[from:to]})
		}
		first, hasContent = next, false
	}
	for i := range t.yamlLines {
		line := strings.TrimRight(t.yamlLine(i), " \t")
		rest, isStart := strings.CutPrefix(line, "---")
		switch {
		case isStart && (rest == "" || rest[0] == ' ' || rest[0] == '\t'):
			cut(i, i)
			hasContent = isContent(rest)
		case line == "..." || strings.HasPrefix(line, "... ") || strings.HasPrefix(line, "...\t"):
			cut(i, i+1)
		case isContent(line) && line[0] != '%':
			hasContent = true
		}
	}
	cut(len(t.yamlLines), 0)
	return chunks
}

// isContent reports whether a line is neither blank nor a comment.
func isContent(line string) bool {
	line = strings.TrimSpace(line)
	return line != "" && line[0] != '#'
}
