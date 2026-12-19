// SPDX-License-Identifier: Apache-2.0

// Package jsonpos walks a JSON document and reports the line of every scalar.
package jsonpos

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// maxDepth bounds nesting: every value carries its whole path.
const maxDepth = 100

// Value is one string, number or boolean with its key path.
type Value struct {
	Path []string // object keys; array elements contribute "[]"
	Text string   // the scalar as text
	Line int      // 1-based line within data
}

// SyntaxError is the error Scalars returns, with the line it was found on.
type SyntaxError struct {
	Line    int // 1-based
	Message string
}

func (e *SyntaxError) Error() string { return e.Message }

// Scalars returns every scalar of the document in order of appearance.
func Scalars(data []byte) ([]Value, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	// Validates the whole document, so that the walk below meets no bad token.
	if err := json.Unmarshal(data, new(json.RawMessage)); err != nil {
		offset := len(data)
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			offset = min(offset, int(syntax.Offset))
		}
		return nil, &SyntaxError{Line: 1 + bytes.Count(data[:offset], []byte("\n")), Message: err.Error()}
	}
	w := walker{data: data, dec: json.NewDecoder(bytes.NewReader(data)), line: 1}
	w.dec.UseNumber()
	if err := w.value(nil); err != nil {
		return nil, err
	}
	return w.values, nil
}

type walker struct {
	data    []byte
	dec     *json.Decoder
	counted int // bytes whose newlines are in line
	line    int
	values  []Value
}

// token reads the next token and moves line to it. A token cannot span lines.
func (w *walker) token() (json.Token, error) {
	tok, err := w.dec.Token()
	end := int(w.dec.InputOffset())
	w.line += bytes.Count(w.data[w.counted:end], []byte("\n"))
	w.counted = end
	if err != nil {
		return nil, &SyntaxError{Line: w.line, Message: err.Error()}
	}
	return tok, nil
}

func (w *walker) value(path []string) error {
	tok, err := w.token()
	if err != nil {
		return err
	}
	switch t := tok.(type) {
	case json.Delim:
		return w.container(t, path)
	case string:
		w.add(path, t)
	case json.Number:
		w.add(path, t.String())
	case bool:
		w.add(path, fmt.Sprint(t))
	}
	return nil
}

// container reads the members of an object or array and its closing token.
func (w *walker) container(open json.Delim, path []string) error {
	if len(path) >= maxDepth {
		return &SyntaxError{Line: w.line, Message: fmt.Sprintf("nested deeper than %d levels", maxDepth)}
	}
	inArray := child(path, "[]")
	for w.dec.More() {
		member := inArray
		if open == '{' {
			key, err := w.token()
			if err != nil {
				return err
			}
			member = child(path, fmt.Sprint(key))
		}
		if err := w.value(member); err != nil {
			return err
		}
	}
	_, err := w.token()
	return err
}

func (w *walker) add(path []string, text string) {
	w.values = append(w.values, Value{Path: path, Text: text, Line: w.line})
}

// child copies, because siblings must not share a backing array.
func child(path []string, key string) []string {
	return append(path[:len(path):len(path)], key)
}
