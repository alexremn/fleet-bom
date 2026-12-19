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
}

// step consumes one character outside quotes, or a whole quoted string.
func (s *splitter) step() {
	c := s.script[s.pos]
	switch {
	case s.skipContinuation():
	case c == '\n' || c == ';' || c == '&' || c == '|':
		s.endCommand()
		s.advance()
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
	default:
		s.startWord()
		s.keep()
	}
}

// quoted reads up to the closing quote, or to the end when there is none.
func (s *splitter) quoted(quote byte) {
	for s.pos < len(s.script) {
		c := s.script[s.pos]
		switch {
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
