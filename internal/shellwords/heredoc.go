// SPDX-License-Identifier: Apache-2.0

package shellwords

import (
	"slices"
	"strings"
)

// maxHeredocs bounds how many ends are looked for in every line. A script has
// two or three heredocs around a line.
const maxHeredocs = 16

// heredoc is what ends one: a line that holds only end, after tabs for "<<-".
type heredoc struct {
	end        string
	isIndented bool
}

// redirection keeps "<", "<<" or "<<<" and notes which heredoc begins.
func (s *splitter) redirection() {
	rest := s.script[s.pos:]
	length := len(rest) - len(strings.TrimLeft(rest, "<"))
	if length == 2 && s.arithmetic == 0 && len(s.begun)+len(s.open) < maxHeredocs {
		after, isIndented := strings.CutPrefix(rest[length:], "-")
		if end := delimiter(strings.TrimLeft(after, " \t")); end != "" {
			s.begun = append(s.begun, heredoc{end, isIndented})
		}
	}
	for range length {
		s.keep()
	}
}

// delimiter reads the first word of text without its quotes.
func delimiter(text string) string {
	var end strings.Builder
	var quote byte
	for i := range len(text) {
		switch c := text[i]; {
		case c == '\n':
			return end.String()
		case c == quote:
			quote = 0
		case quote != 0:
			end.WriteByte(c)
		case c == '\'' || c == '"':
			quote = c
		case strings.IndexByte(" \t\r;&|<>()", c) >= 0:
			return end.String()
		case c != '\\':
			end.WriteByte(c)
		}
	}
	return end.String()
}

// openHeredocs is called where a line begins: the heredocs of the line before
// follow, the first one first.
func (s *splitter) openHeredocs() {
	for _, h := range slices.Backward(s.begun) {
		s.open = append(s.open, h)
	}
	s.begun = nil
}

// ended returns the index in open of the heredoc that ends in this line, or -1.
// An outer one counts too: "1<<2" looks like a heredoc and never ends.
func (s *splitter) ended() int {
	if len(s.open) == 0 || s.pos == 0 || s.script[s.pos-1] != '\n' {
		return -1
	}
	rest := s.script[s.pos:]
	for i, h := range slices.Backward(s.open) {
		line := rest
		if h.isIndented {
			line = strings.TrimLeft(line, "\t")
		}
		after, found := strings.CutPrefix(line, h.end)
		if after = strings.TrimPrefix(after, "\r"); found && (after == "" || after[0] == '\n') {
			return i
		}
	}
	return -1
}

// endHeredoc skips the line that ends the heredoc with this index.
func (s *splitter) endHeredoc(index int) {
	s.endCommand()
	s.open = s.open[:index]
	for s.pos < len(s.script) {
		c := s.script[s.pos]
		s.advance()
		if c == '\n' {
			return
		}
	}
}
