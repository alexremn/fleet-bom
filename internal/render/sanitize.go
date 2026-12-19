// SPDX-License-Identifier: Apache-2.0

package render

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The runner looks for "##[command]" anywhere in a line and for "::command::"
// after leading white space. Its searches are culture-sensitive: they skip
// characters that have no weight, such as a zero-width space. So both patterns
// allow anything that is not printable ASCII between the characters they look for.
var (
	legacyCommand = regexp.MustCompile(`(#[^ -~]*)\[`)
	lineCommand   = regexp.MustCompile(`^([^!-~]*):([^!-~]*:)`)
)

// Printable makes a text from a scanned file safe for a terminal and a CI log.
// Whatever is not a graphic character (controls, bidi and zero-width characters,
// line separators) and every byte that is not UTF-8 becomes a Go escape, and
// "##[", which would start a workflow command in a GitHub Actions log, is broken.
func Printable(s string) string { return printable(s, "") }

// printable is Printable, except for the characters in keep.
func printable(s, keep string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		char := s[i : i+size]
		isInvalid := r == utf8.RuneError && size == 1
		if isInvalid || !unicode.IsGraphic(r) && !strings.ContainsRune(keep, r) {
			quoted := strconv.QuoteToASCII(char)
			char = quoted[1 : len(quoted)-1]
		}
		b.WriteString(char)
		i += size
	}
	return legacyCommand.ReplaceAllString(b.String(), `${1}\x5b`)
}

// terminalLine keeps a line that begins with a value from being a "::command::".
func terminalLine(s string) string {
	return lineCommand.ReplaceAllString(s, `${1}\x3a${2}`)
}

// oneLine joins the lines of a text from the catalog.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

var newlines = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

var markdownSpecial = strings.NewReplacer(
	`\`, `\\`, "|", `\|`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`)

// atSigns finds, in this order, URLs, e-mail addresses, references such as
// actions/checkout@v5, and what is left: @user and @org/team, which would notify.
var atSigns = regexp.MustCompile(`(?i)https?://[^\s<>]*[^\s<>.,;:!?'")\]]` +
	`|\w[\w.+-]*@[\w-]+(?:\.[\w-]+)*\.[a-z0-9]+` +
	`|\w@[\w-]*` +
	`|@[a-z0-9][\w-]*(?:/[\w.-]*[\w-])?`)

// markdownText is a text from the catalog as plain Markdown. Mentions are set in
// code spans; URLs in angle brackets, because an escape would become part of them.
func markdownText(s string) string {
	s = Printable(newlines.Replace(s))
	var b strings.Builder
	end := 0
	for _, at := range atSigns.FindAllStringIndex(s, -1) {
		b.WriteString(markdownSpecial.Replace(s[end:at[0]]))
		switch token := s[at[0]:at[1]]; {
		case strings.Contains(token, "://"):
			b.WriteString(markdownURL(token))
		case token[0] == '@':
			b.WriteString("`" + token + "`")
		default:
			b.WriteString(markdownSpecial.Replace(token))
		}
		end = at[1]
	}
	b.WriteString(markdownSpecial.Replace(s[end:]))
	return b.String()
}

var backticks = regexp.MustCompile("`+")

// markdownCode is a value as a code span, "-" when it is empty.
func markdownCode(s string) string {
	if s == "" {
		return "-"
	}
	s = Printable(newlines.Replace(s))
	fence := "`"
	for _, run := range backticks.FindAllString(s, -1) {
		if len(run) >= len(fence) {
			fence = run + "`"
		}
	}
	if len(fence) > 1 || strings.Trim(s, " ") != s {
		s = " " + s + " " // a code span loses one space on each side
	}
	return fence + s + fence
}

// markdownCell is markdownCode for a table, where "|" ends a cell even in code.
// A backslash before the "|" is written \x5c, so that no Markdown implementation
// can read it as escaping the escape.
func markdownCell(s string) string {
	return cellPipes.Replace(markdownCode(s))
}

var cellPipes = strings.NewReplacer(`\|`, `\x5c\|`, "|", `\|`)

// markdownURL is a URL in angle brackets. What would end the link or a table
// cell, or start a workflow command, is percent-encoded.
func markdownURL(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if c := s[i]; c <= ' ' || c >= 0x7f || c == '<' || c == '>' || c == '[' || c == '\\' || c == '|' {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return "<" + b.String() + ">"
}

// csvCell keeps a spreadsheet from reading a value as a formula.
func csvCell(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// The escapes of @actions/core for the data and the properties of a command.
var (
	githubDataEscapes     = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	githubPropertyEscapes = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
)

func githubData(s string) string     { return githubDataEscapes.Replace(printable(s, "\r\n")) }
func githubProperty(s string) string { return githubPropertyEscapes.Replace(printable(s, "\r\n")) }

// sarifText escapes what makes a link in a SARIF plain text message (3.11.6).
var sarifText = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)

// relativeURI percent-encodes a slash-separated path. A colon is encoded too:
// in the first segment it would make a scheme.
func relativeURI(path string) string {
	segments := strings.Split(strings.ToValidUTF8(path, "\uFFFD"), "/")
	for i, segment := range segments {
		segments[i] = strings.ReplaceAll(url.PathEscape(segment), ":", "%3A")
	}
	return strings.Join(segments, "/")
}
