// SPDX-License-Identifier: Apache-2.0

package dockerfile

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/parser"
	"github.com/moby/buildkit/frontend/dockerfile/shell"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/shellwords"
)

var (
	assignment = regexp.MustCompile(`^([A-Za-z_]\w*)(\+?)=`)
	// scriptFlag is the flag before a nested script: sh -c, bash -exc, su -c.
	scriptFlag = regexp.MustCompile(`^-[a-z]*c$`)
)

// run is the state of one RUN instruction.
type run struct {
	*file
	first int   // index in file.lines of the first line
	end   int   // index after the last line
	vars  layer // the shell's variables on top of the stage's
	lex   *shell.Lex
	seen  map[string]bool
}

func (f *file) run(node *parser.Node, start, end int) {
	r := &run{file: f, first: start - 1, end: min(end, len(f.lines)), vars: layer{env: env{}, below: f.vars}, seen: map[string]bool{}}
	r.lex = shell.NewLex(parser.DefaultEscapeToken)
	r.lex.SkipProcessQuotes = true // shellwords removed them

	for _, flag := range node.Flags {
		mount, isMount := strings.CutPrefix(flagText(flag), "--mount=")
		if !isMount {
			continue
		}
		for field := range strings.SplitSeq(mount, ",") {
			key, ref, _ := strings.Cut(strings.Trim(field, `"`), "=")
			if strings.EqualFold(key, "from") && ref != "" {
				f.image(ref, "RUN --mount", r.locate(ref, 0), len(f.stages))
			}
		}
	}
	if node.Attributes["json"] {
		var words []shellwords.Word
		for item := node.Next; item != nil; item = item.Next {
			words = append(words, shellwords.Word{Text: item.Value})
		}
		r.command(words)
		return
	}
	for i, words := range shellwords.Split(script(f.lines[r.first:r.end], string(f.escape))) {
		if i == 0 {
			words = withoutInstruction(words)
		}
		r.command(words)
	}
}

// script rebuilds the shell text of an instruction, heredocs included, so that
// every word keeps its line: the parser joins continued lines and forgets where
// they were. Comments and blank lines inside the instruction become empty
// continuation lines, as in Docker.
func script(lines []string, escape string) string {
	var b strings.Builder
	isContinued := true
	for i, line := range lines {
		line = strings.TrimRight(line, "\r")
		if isContinued {
			trimmed := strings.TrimSpace(line)
			if i > 0 && (trimmed == "" || trimmed[0] == '#') {
				b.WriteString("\\\n")
				continue
			}
			before, found := strings.CutSuffix(strings.TrimRight(line, " \t"), escape)
			if isContinued = found && !strings.HasSuffix(before, escape); isContinued {
				line = before + `\`
			}
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// withoutInstruction drops "RUN --mount=..." and "ONBUILD RUN".
func withoutInstruction(words []shellwords.Word) []shellwords.Word {
	for len(words) > 0 && (strings.EqualFold(words[0].Text, "ONBUILD") || strings.EqualFold(words[0].Text, "RUN") ||
		strings.HasPrefix(words[0].Text, "--")) {
		words = words[1:]
	}
	return words
}

// command reads one shell command. The package manager may stand behind any
// prefix: an assignment, a keyword, sudo, env, timeout, xargs.
func (r *run) command(words []shellwords.Word) {
	words = r.assignments(words)
	if len(words) == 0 || words[0].Text == "echo" || words[0].Text == "printf" {
		return
	}
	isPiped := false
	failed := 0 // words before this index belong to a package manager that installs nothing
	for i, word := range words {
		if i > 0 && scriptFlag.MatchString(words[i-1].Text) {
			for _, nested := range shellwords.Split(word.Text) {
				for j := range nested {
					nested[j].Line += word.Line
				}
				r.command(nested)
			}
		}
		if word.Text == "xargs" {
			isPiped = true
		}
		if i < failed {
			continue
		}
		program := path.Base(strings.TrimLeft(strings.TrimPrefix(word.Text, "$("), "(`"))
		manager, isManager := managers[strings.TrimPrefix(program, "xx-")] // tonistiigi/xx wraps them
		if !isManager {
			continue
		}
		packages, read, isInstall := manager.packages(words[i+1:])
		if !isInstall {
			failed = i + 1 + read
			continue
		}
		if isPiped {
			r.unresolved("xargs", manager.via, word.Line)
		}
		for _, pkg := range packages {
			if r.found.IsFull() {
				return
			}
			r.install(pkg, manager.via)
		}
		return
	}
}

// assignments skips what can stand before a command and records the variables
// set there. A variable that gets a second value is unknown: the two are
// usually the branches of a condition.
func (r *run) assignments(words []shellwords.Word) []shellwords.Word {
	for i := 0; i < len(words); i++ {
		text := strings.TrimLeft(words[i].Text, "(")
		switch text {
		case "", "{", "!", "if", "then", "else", "elif", "while", "until", "do", "time",
			"export", "local", "readonly", "declare", "sudo", "env":
			continue
		case "case":
			for i+1 < len(words) && words[i].Text != "in" {
				i++
			}
			continue
		}
		if strings.HasSuffix(text, ")") { // a pattern of case
			continue
		}
		name := assignment.FindStringSubmatch(text)
		if name == nil {
			return words[i:]
		}
		value := r.expandWord(text[len(name[0]):])
		old, isSet := r.vars.Get(name[1])
		if name[2] != "" {
			value = old + value
			if len(value) > maxValue || !r.spend(len(value)) {
				value = model.Unknown
			}
		}
		// A list that grows keeps its packages.
		if isSet && old != value && !strings.HasPrefix(value, old+" ") {
			value = model.Unknown
		}
		r.vars.env[name[1]] = value
	}
	return nil
}

// expandWord replaces variables; the output of a command is unknown.
func (r *run) expandWord(word string) string {
	word = strings.ReplaceAll(word, "\\\n", "")
	tail := ""
	if i := strings.IndexByte(word, '`'); i >= 0 {
		word, tail = word[:i], model.Unknown
	}
	if i := strings.Index(word, "$("); i >= 0 {
		word, tail = word[:i], model.Unknown
	}
	return r.expand(r.lex, word, r.vars).text + tail
}

// install records the runtimes one word of a package list stands for.
func (r *run) install(word shellwords.Word, via string) {
	written := word.Text
	if !strings.ContainsAny(written, "(`") {
		written = strings.TrimRight(written, ")`")
	}
	for _, text := range strings.Fields(r.expandWord(written)) {
		if strings.HasPrefix(text, model.Unknown) || openName.MatchString(text) {
			r.unresolved(written, via, word.Line)
			continue
		}
		c, ok := runtimePackage(text)
		if !ok || r.seen[c.Name+" "+c.Version] {
			continue
		}
		r.seen[c.Name+" "+c.Version] = true
		line := r.locate(written, word.Line)
		if strings.Contains(written, "$") && !strings.Contains(text, model.Unknown) {
			line = r.locateExpanded(text, line)
		}
		r.add(c, written, via, line)
	}
}

func (r *run) unresolved(written, via string, offset int) {
	r.warn(model.NoteUnresolved, r.first+offset+1,
		"packages "+strconv.Quote(model.ClipRaw(written))+" of "+via+" are not resolved")
}

// locate returns the number of the first line that contains text, searching
// from the line the shell word is on; a quoted word can start before it.
func (r *run) locate(text string, offset int) int {
	return r.search(text, r.first+offset, r.first+offset+1)
}

// locateExpanded finds a package that came out of a shell variable where the
// variable was set. otherwise is the line that uses it.
func (r *run) locateExpanded(text string, otherwise int) int {
	return r.search(text, r.first, otherwise)
}

func (r *run) search(text string, from, otherwise int) int {
	for i := from; i < r.end && r.spend(len(r.lines[i])+1); i++ {
		if strings.Contains(r.lines[i], text) {
			return i + 1
		}
	}
	return otherwise
}
