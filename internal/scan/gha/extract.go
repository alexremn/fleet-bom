// SPDX-License-Identifier: Apache-2.0

// Package gha is one of the five extractors: GitHub Actions workflows and
// action.yml files.
package gha

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
)

// file collects what one file declares.
type file struct {
	path      string
	calls     *callIndex
	deferred  []func() // what emits the components, see Extract
	budget    int      // node visits left, see spend
	exhausted bool     // the budget or the depth limit was hit
	found     *model.Found
}

// maxSize bounds the files of one repository that are in memory together: a
// syntax tree takes up to a hundred times the memory of its source.
const maxSize = 16 << 20

// Extract implements model.Extractor. It walks every file before it resolves
// anything, because the inputs of one file get their values in others.
func Extract(repo *model.Repo) ([]model.Component, []model.Warning) {
	found := model.NewFound("workflows and actions")
	var files []*file
	size, jobs := 0, 0
	isTooLarge, stoppedAt := false, ""
	calls := &callIndex{repo: repo, byTarget: map[string][]call{}, matrices: map[*yaml.Node][]*combination{}}
	for _, path := range repo.Files {
		fileType := model.Classify(path)
		if fileType != model.FileWorkflow && fileType != model.FileAction {
			continue
		}
		data, err := repo.Read(path)
		if err != nil {
			found.Warn(model.ReadWarning(path, err))
			continue
		}
		if size += len(data); size > maxSize {
			isTooLarge, stoppedAt = true, path
			break
		}
		f := &file{path: path, calls: calls, budget: maxVisits, found: found}
		f.read(data, fileType)
		files = append(files, f)
		// A step waits for the last file and then gives a component or a note.
		if jobs += len(f.deferred); jobs > model.MaxComponents || found.IsFull() {
			stoppedAt = path
			break
		}
	}
	for _, f := range files {
		f.budget = maxVisits // what was walked before a limit is still reported
		for _, emit := range f.deferred {
			if found.IsFull() {
				break
			}
			emit()
		}
		if f.exhausted {
			f.warn(model.WarnParse, 0, "document too large or too deeply aliased")
		}
	}
	switch {
	case isTooLarge && !found.IsFull():
		found.Warn(model.Warning{
			Code: model.WarnTooLarge, File: stoppedAt,
			Message: fmt.Sprintf("more than %d MiB of workflows and actions; the rest of them is not read", maxSize>>20),
		})
	case stoppedAt != "":
		found.Fill(stoppedAt)
	}
	return found.Components, found.Warnings
}

// read walks every document of the file. GitHub allows one; a second one is
// read as well, because ignoring it would be silent.
func (f *file) read(data []byte, fileType model.FileType) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var document yaml.Node
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			f.parseError(err)
			break
		}
		root := deref(document.Content[0])
		switch {
		case fileType == model.FileAction:
			f.action(root)
		case root.Kind == yaml.MappingNode:
			f.workflow(root)
		case root.ShortTag() != nullTag:
			f.warn(model.WarnParse, root.Line, "workflow is not a mapping")
		}
	}
}

var errorLine = regexp.MustCompile(`^yaml: line (\d+): `)

func (f *file) parseError(err error) {
	message, line := err.Error(), 0
	if m := errorLine.FindStringSubmatch(message); m != nil {
		line, _ = strconv.Atoi(m[1])
		message = message[len(m[0]):]
	}
	f.warn(model.WarnParse, line, "invalid YAML: "+strings.TrimPrefix(message, "yaml: "))
}

func (f *file) warn(code string, line int, message string) {
	f.found.Warn(model.Warning{Code: code, File: f.path, Line: line, Message: message})
}

// note records a reference whose name could not be resolved.
func (f *file) note(v literal, message string) {
	f.found.Warn(model.Warning{
		Code: model.NoteUnresolved, File: v.file, Line: v.line, Message: message + oneLine(v.raw),
	})
}

// add stores a component declared by v.
func (f *file) add(c model.Component, v literal) {
	c.Source, c.File, c.Line, c.Raw = model.SourceActions, v.file, v.line, oneLine(v.raw)
	if c.Via == "" {
		c.Via = v.via
	}
	f.found.Add(c)
}

// oneLine prepares source text for output.
func oneLine(s string) string { return strings.ReplaceAll(model.ClipRaw(s), "\n", " ") }
