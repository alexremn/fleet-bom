// SPDX-License-Identifier: Apache-2.0

package hcl

import "strings"

// Where a text comes from is marked inside a copy of the text, so that it
// survives concatenation and the JSON parser. These characters are for private
// use; literal removes them from every file.
const (
	referenceStart = '\uE000' // came through a reference
	referenceEnd   = '\uE001'
	variableStart  = '\uE002' // written in a variable file
	variableEnd    = '\uE003'
	marks          = "\uE000\uE001\uE002\uE003"
)

// text is a value that may contain model.Unknown; why says what the unknown
// part depends on.
type text struct {
	value  string
	why    string
	marked string // value with marks, "" when it has none
}

var unmark = strings.NewReplacer("\uE000", "", "\uE001", "", "\uE002", "", "\uE003", "")

// fromMarked returns the text that marked stands for.
func fromMarked(marked, why string) text {
	if !strings.ContainsAny(marked, marks) {
		return text{value: marked, why: why}
	}
	return text{unmark.Replace(marked), why, marked}
}

func (t text) withMarks() string {
	if t.marked != "" {
		return t.marked
	}
	return t.value
}

// isReferenced reports whether any part came through a reference. The text of
// such a part is shown only when its form says that it is no secret.
func (t text) isReferenced() bool { return strings.ContainsRune(t.marked, referenceStart) }

// referenced returns t as the value of a reference.
func referenced(t text) text {
	inner := strings.Map(func(c rune) rune {
		if c == referenceStart || c == referenceEnd {
			return -1
		}
		return c
	}, t.withMarks())
	return text{t.value, t.why, string(referenceStart) + inner + string(referenceEnd)}
}

// partOf returns a part of the value of t.
func partOf(t text, part string) text {
	if t.isReferenced() {
		return referenced(text{value: part})
	}
	return text{value: part}
}

// fromVariableFile returns the text of a literal in a variable file. Nothing
// but a reference leads there.
func fromVariableFile(value string) text {
	return referenced(text{value: value, marked: string(variableStart) + value + string(variableEnd)})
}

// own returns the text with everything that came through a reference unresolved.
func (t text) own() string { return t.mask(false) }

// committed is own, but keeps what does not come from a variable file. Those
// are often not committed, because they hold secrets.
func (t text) committed() string { return t.mask(true) }

func (t text) mask(keepsCommitted bool) string {
	var b strings.Builder
	isReference, isVariable, isHidden := false, false, false
	for _, c := range t.withMarks() {
		switch c {
		case referenceStart, referenceEnd:
			isReference = c == referenceStart
		case variableStart, variableEnd:
			isVariable = c == variableStart
		default:
			hide := isReference && (isVariable || !keepsCommitted)
			if !hide {
				b.WriteRune(c)
			} else if !isHidden {
				b.WriteString(unresolved)
			}
			isHidden = hide
		}
	}
	return b.String()
}

// reduced returns the text with every value of a reference passed through keep.
func (t text) reduced(keep func(string) string) string {
	var b strings.Builder
	rest := t.withMarks()
	for {
		before, after, found := strings.Cut(rest, string(referenceStart))
		b.WriteString(unmark.Replace(before))
		if !found {
			return b.String()
		}
		value, next, _ := strings.Cut(after, string(referenceEnd))
		b.WriteString(keep(unmark.Replace(value)))
		rest = next
	}
}

// markStrings prepares a marked JSON text for the parser: marks stay only
// inside of strings, where they are ordinary characters.
func markStrings(marked string) string {
	if !strings.ContainsAny(marked, marks) {
		return marked
	}
	var b strings.Builder
	isReference, isVariable, inString, escaped := false, false, false, false
	open := func(start, end rune, when bool) {
		if when && inString {
			b.WriteRune(start)
		} else if when {
			b.WriteRune(end)
		}
	}
	for _, c := range marked {
		switch c {
		case referenceStart, referenceEnd:
			isReference = c == referenceStart
		case variableStart, variableEnd:
			isVariable = c == variableStart
		}
		switch {
		case strings.ContainsRune(marks, c):
			if inString {
				b.WriteRune(c)
			}
		case c == '"' && !escaped:
			inString = !inString
			if inString {
				b.WriteRune(c)
			}
			open(referenceStart, referenceEnd, isReference)
			open(variableStart, variableEnd, isVariable)
			if !inString {
				b.WriteRune(c)
			}
		default:
			b.WriteRune(c)
			escaped = c == '\\' && inString && !escaped
			continue
		}
		escaped = false
	}
	return b.String()
}
