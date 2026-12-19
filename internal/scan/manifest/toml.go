// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"bytes"
	"errors"

	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
)

// tomlWalker calls visit for every scalar of a document, in order. The path
// has the form of jsonpos.Value.Path and is only valid during the call. An
// empty array or inline table is visited once, with an empty text.
type tomlWalker struct {
	data    []byte
	counted int // bytes whose newlines are in line
	line    int
	visit   func(path []string, text string, line int)
}

func walkTOML(data []byte, visit func(path []string, text string, line int)) error {
	w := tomlWalker{data: data, line: 1, visit: visit}
	var p unstable.Parser
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		e := p.Expression()
		key := e.Key()
		if e.Kind == unstable.KeyValue {
			w.value(w.key(table, key), e.Value())
		} else {
			table = w.key(nil, key)
		}
	}
	if p.Error() == nil {
		return nil
	}
	var syntax *unstable.ParserError
	if errors.As(p.Error(), &syntax) {
		w.moveTo(cap(data) - cap(syntax.Highlight)) // Highlight is a subslice of data
	}
	return &jsonpos.SyntaxError{Line: w.line, Message: p.Error().Error()}
}

// moveTo advances line to the one that holds offset. Offsets only grow.
func (w *tomlWalker) moveTo(offset int) {
	if offset = min(offset, len(w.data)); offset > w.counted {
		w.line += bytes.Count(w.data[w.counted:offset], []byte("\n"))
		w.counted = offset
	}
}

func (w *tomlWalker) key(path []string, parts unstable.Iterator) []string {
	for parts.Next() {
		w.moveTo(int(parts.Node().Raw.Offset))
		path = append(path, string(parts.Node().Data))
	}
	return path
}

func (w *tomlWalker) value(path []string, n *unstable.Node) {
	if n.Kind != unstable.Array && n.Kind != unstable.InlineTable {
		w.moveTo(int(n.Raw.Offset))
		w.visit(path, string(n.Data), w.line)
		return
	}
	children := n.Children()
	isEmpty := true
	for children.Next() {
		isEmpty = false
		if child := children.Node(); child.Kind == unstable.KeyValue {
			w.value(w.key(path, child.Key()), child.Value())
		} else {
			w.value(append(path, "[]"), child)
		}
	}
	if isEmpty {
		w.visit(path, "", w.line)
	}
}
