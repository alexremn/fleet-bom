// SPDX-License-Identifier: Apache-2.0

// Package shellwords splits shell text into commands and words. It is a
// tokenizer, not an interpreter: no expansion of variables or globs.
package shellwords

import "strings"

// Word is one shell word with quotes removed.
type Word struct {
	Text string
	Line int // 0-based line of the first byte of the word within the input
}

// Split returns the commands of a script. Commands are separated by newlines,
// ";", "&&", "||", "|" and "&" outside quotes; a backslash-newline continues a
// line; "#" starts a comment at the start of a word.
//
// The lines of a heredoc are commands too, as they can be a script. A quote
// that is open at the end of a heredoc, as in "Don't", ends there.
func Split(script string) [][]Word {
	s := splitter{script: script}
	for s.pos < len(s.script) {
		s.step()
	}
	s.endCommand()
	return s.commands
}

type splitter struct {
	script string
	pos    int
	line   int

	commands [][]Word
	command  []Word
	word     strings.Builder
	inWord   bool
	wordLine int

	arithmetic int // how many "((" of this line are open; "<<" is a shift there
	lineEnd    int // of the line that lastClose belongs to
	lastClose  int // where the last "))" of that line is, -1 without one

	begun []heredoc // those that begin after this line
	open  []heredoc // those around this line, the innermost last
}

// step consumes one character outside quotes, or a whole quoted string.
func (s *splitter) step() {
	if i := s.ended(); i >= 0 {
		s.endHeredoc(i)
		return
	}
	c := s.script[s.pos]
	switch {
	case s.skipContinuation():
	case c == '\n' || c == ';' || c == '&' || c == '|':
		s.endCommand()
		s.advance()
		if c == '\n' {
			s.arithmetic = 0
			s.openHeredocs()
		}
	case c == ' ' || c == '\t' || c == '\r':
		s.endWord()
		s.advance()
	case c == '#' && !s.inWord:
		for s.pos < len(s.script) && s.script[s.pos] != '\n' {
			s.pos++
		}
	case c == '\'' || c == '"':
		s.startWord()
		s.advance()
		s.quoted(c)
	case c == '\\' && s.pos+1 < len(s.script):
		s.startWord()
		s.advance()
		s.keep()
	case c == '<':
		s.startWord()
		s.redirection()
	case strings.HasPrefix(s.script[s.pos:], "(("):
		s.startWord()
		if s.isClosed() { // else these are two subshells
			s.arithmetic++
		}
		s.keep()
		s.keep()
	case strings.HasPrefix(s.script[s.pos:], "))"):
		s.startWord()
		s.arithmetic = max(0, s.arithmetic-1)
		s.keep()
		s.keep()
	default:
		s.startWord()
		s.keep()
	}
}

// isClosed reports whether a "))" follows on this line. It searches a line once.
func (s *splitter) isClosed() bool {
	if s.pos >= s.lineEnd {
		line, _, _ := strings.Cut(s.script[s.pos:], "\n")
		s.lineEnd, s.lastClose = s.pos+len(line), -1
		if i := strings.LastIndex(line, "))"); i >= 0 {
			s.lastClose = s.pos + i
		}
	}
	return s.pos < s.lastClose
}

// quoted reads up to the closing quote, or to the end of the heredoc or of the
// script when there is none.
func (s *splitter) quoted(quote byte) {
	for s.pos < len(s.script) {
		c := s.script[s.pos]
		switch {
		case s.ended() >= 0:
			return
		case c == quote:
			s.advance()
			return
		case quote == '"' && s.skipContinuation():
		case quote == '"' && c == '\\' && s.pos+1 < len(s.script) && strings.IndexByte("\\\"$`", s.script[s.pos+1]) >= 0:
			s.advance()
			s.keep()
		default:
			s.keep()
		}
	}
}

// skipContinuation consumes a backslash followed by a line break.
func (s *splitter) skipContinuation() bool {
	for _, lineBreak := range []string{"\\\n", "\\\r\n"} {
		if strings.HasPrefix(s.script[s.pos:], lineBreak) {
			s.pos += len(lineBreak)
			s.line++
			return true
		}
	}
	return false
}

// keep adds the current character to the word.
func (s *splitter) keep() {
	s.word.WriteByte(s.script[s.pos])
	s.advance()
}

func (s *splitter) advance() {
	if s.script[s.pos] == '\n' {
		s.line++
	}
	s.pos++
}

func (s *splitter) startWord() {
	if !s.inWord {
		s.inWord, s.wordLine = true, s.line
	}
}

func (s *splitter) endWord() {
	if s.inWord {
		s.command = append(s.command, Word{Text: s.word.String(), Line: s.wordLine})
		s.word.Reset()
		s.inWord = false
	}
}

func (s *splitter) endCommand() {
	s.endWord()
	if len(s.command) > 0 {
		s.commands = append(s.commands, s.command)
		s.command = nil
	}
}
