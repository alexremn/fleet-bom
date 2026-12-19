// SPDX-License-Identifier: Apache-2.0

// Package dockerfile is one of the five extractors. It reads the base images,
// the images named by COPY --from and RUN --mount, and the language runtimes
// installed with apk or apt.
package dockerfile

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/command"
	"github.com/moby/buildkit/frontend/dockerfile/parser"
	"github.com/moby/buildkit/frontend/dockerfile/shell"

	"github.com/alexremn/fleet-bom/internal/model"
)

var (
	// templateControl is an action that prints nothing: Jinja, Go templates, and
	// the "{{ ) else ( -}}" of the official images. Left in place, it would end
	// the RUN it stands in.
	templateControl = regexp.MustCompile(`\{%.*?%\}|\{\{-?\s*(?:\)|(?:if|else|end|range|with|define|block)\b).*?\}\}`)
	templateValue   = regexp.MustCompile(`\{\{.*?\}\}`)
)

// Extract implements model.Extractor.
func Extract(repo *model.Repo) ([]model.Component, []model.Warning) {
	found := model.NewFound("Dockerfiles")
	for _, path := range repo.Files {
		if found.IsFull() {
			break
		}
		if model.Classify(path) != model.FileDockerfile {
			continue
		}
		content, err := repo.Read(path)
		if err != nil {
			found.Warn(model.ReadWarning(path, err))
			continue
		}
		f := file{path: path, found: found}
		f.read(content)
	}
	return found.Components, found.Warnings
}

// file is the state of one Dockerfile while its instructions are walked.
type file struct {
	path   string
	lines  []string
	escape rune
	lex    *shell.Lex

	stages  []string       // lower-cased names of all stages, "" for one without a name
	index   map[string]int // the first stage of each name
	current int            // number of FROM instructions seen so far
	inStage bool           // after a FROM: the base image can have set any variable
	work    int            // see maxWork
	globals env            // ARGs before the first FROM
	vars    env            // ARGs and ENVs of the current stage
	fromEnv map[string]bool

	found *model.Found
}

func (f *file) read(content []byte) {
	if bytes.IndexByte(content, 0) >= 0 {
		f.warn(model.WarnParse, 0, "not a UTF-8 text file")
		return
	}
	if hasTooManyWords(content) {
		f.warn(model.WarnTooLarge, 0, fmt.Sprintf("more than %d words", maxWords))
		return
	}
	text := strings.TrimPrefix(string(bytes.ToValidUTF8(content, []byte("?"))), "\ufeff")
	text = templateControl.ReplaceAllString(text, "")
	text = templateValue.ReplaceAllString(text, model.Unknown)
	f.lines = strings.Split(text, "\n")
	if !hasInstruction(f.lines) {
		return
	}
	result, err := parser.Parse(strings.NewReader(text))
	if err != nil {
		f.warn(model.WarnParse, errorLine(err), err.Error())
	}
	if result == nil {
		return
	}
	f.escape = result.EscapeToken
	f.lex = shell.NewLex(result.EscapeToken)
	f.globals = env{}
	f.vars = f.globals
	f.index = map[string]int{}
	var skipped []*parser.Node
	for _, node := range result.AST.Children {
		if _, isKnown := command.Commands[strings.ToLower(node.Value)]; !isKnown {
			skipped = append(skipped, node)
		} else if strings.EqualFold(node.Value, "FROM") {
			name := stageName(node)
			if _, isTaken := f.index[name]; !isTaken {
				f.index[name] = len(f.stages)
			}
			f.stages = append(f.stages, name)
		}
	}
	if len(skipped) > 0 {
		f.warn(model.NoteUnresolved, skipped[0].StartLine, fmt.Sprintf(
			"unknown instruction %q is skipped (%d in this file)", model.ClipRaw(skipped[0].Value), len(skipped)))
	}
	for _, node := range result.AST.Children {
		if f.found.IsFull() {
			return
		}
		f.instruction(node, node.StartLine, node.EndLine)
	}
}

// maxWords bounds the syntax tree of one file, which has a node for every word
// and every line.
const maxWords = 2_000_000

func hasTooManyWords(content []byte) bool {
	words := 0
	for range bytes.FieldsSeq(content) {
		if words++; words > maxWords {
			return true
		}
	}
	return false
}

func hasInstruction(lines []string) bool {
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			return true
		}
	}
	return false
}

func errorLine(err error) int {
	var located *parser.LocationError
	if errors.As(err, &located) && len(located.Locations) > 0 && len(located.Locations[0]) > 0 {
		return located.Locations[0][0].Start.Line
	}
	return 0
}

// instruction handles one instruction. The lines are passed because the child
// of an ONBUILD has none.
func (f *file) instruction(node *parser.Node, start, end int) {
	switch strings.ToUpper(node.Value) {
	case "FROM":
		f.from(node, start)
	case "ARG":
		f.arg(node)
	case "ENV":
		f.env(node)
	case "COPY", "ADD":
		for _, flag := range node.Flags {
			if ref, found := strings.CutPrefix(flagText(flag), "--from="); found {
				f.image(ref, strings.ToUpper(node.Value)+" --from", start, len(f.stages))
			}
		}
	case "RUN":
		f.run(node, start, end)
	case "ONBUILD":
		if node.Next != nil && len(node.Next.Children) > 0 {
			f.instruction(node.Next.Children[0], start, end)
		}
	}
}

func (f *file) from(node *parser.Node, line int) {
	f.vars, f.inStage = f.globals, false
	if node.Next != nil && node.Next.Value != "" {
		f.image(node.Next.Value, "FROM", line, min(f.current, len(f.stages)))
	}
	f.current++
	f.inStage = true
	f.vars = env{}
	f.fromEnv = map[string]bool{}
}

// flagText repairs a flag: the parser turns each of its bytes into a rune.
func flagText(flag string) string {
	text := make([]byte, 0, len(flag))
	for _, r := range flag {
		if r > 0xff {
			return flag
		}
		text = append(text, byte(r&0xff))
	}
	return string(text)
}

// stageName returns the name after AS. A templated reference can be several
// words, so AS is not always the second one.
func stageName(from *parser.Node) string {
	for node := from.Next; node != nil; node = node.Next {
		if strings.EqualFold(node.Value, "AS") && node.Next != nil {
			return strings.ToLower(node.Next.Value)
		}
	}
	return ""
}

// arg declares build arguments. One without a default stays undeclared, except
// that inside a stage it takes the default of the global one.
func (f *file) arg(node *parser.Node) {
	for word := node.Next; word != nil; word = word.Next {
		name, value, hasDefault := strings.Cut(word.Value, "=")
		if f.fromEnv[name] {
			continue // ENV always wins over ARG
		}
		if hasDefault {
			f.vars[name] = f.expand(f.lex, value, f.vars).text
		} else if value, found := f.globals[name]; found {
			f.vars[name] = value
		}
	}
}

// env reads the parser's chain of name, value and separator.
func (f *file) env(node *parser.Node) {
	if f.current == 0 || len(node.Flags) > 0 {
		return
	}
	values := env{} // apart: the values of one ENV do not see each other
	for name := node.Next; name != nil && name.Next != nil && name.Next.Next != nil; name = name.Next.Next.Next {
		values[name.Value] = f.expand(f.lex, name.Next.Value, f.vars).text
		f.fromEnv[name.Value] = true
	}
	maps.Copy(f.vars, values)
}

// add records a component; raw is the text as written.
func (f *file) add(c model.Component, raw, via string, line int) {
	c.Raw, c.Via = model.ClipRaw(raw), via
	c.Source, c.File, c.Line = model.SourceDockerfile, f.path, line
	f.found.Add(c)
}

func (f *file) warn(code string, line int, message string) {
	f.found.Warn(model.Warning{
		Code: code, File: f.path, Line: line, Message: strings.ReplaceAll(message, model.Unknown, "?"),
	})
}
