// SPDX-License-Identifier: Apache-2.0

// Package gates finds Kubernetes feature gates in flag lists and free text.
package gates

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/shellwords"
)

// Gate is one "Name=value" pair.
type Gate struct {
	Name  string
	Value string // "true", "false", or "" when the value is not a literal
	Index int    // FromArgs: index of the argument; FromText: 0-based line; ParseList: 0
}

const (
	blanks = " \t\r\n"
	quotes = `"'`

	// maxQuoting is how many levels of quoting are unwrapped one by one.
	maxQuoting = 8
	// maxLineDrift is how far below the start of a quoted word a gate is looked up.
	maxLineDrift = 100
)

var (
	gateName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	// flagWithList also accepts the flag as another setting's value:
	// --kubelet-extra-args=--feature-gates=A=true, KUBELET_EXTRA_ARGS=--feature-gates=A=true.
	flagWithList = regexp.MustCompile(`(?s)^(?:\S*=)?-{0,2}feature[-_]gates=(.*)$`)
	flagAlone    = regexp.MustCompile(`^--?feature[-_]gates$`)
	nextFlag     = regexp.MustCompile(`\s-`)
)

// ParseList parses the value of --feature-gates: "A=true,B=false".
func ParseList(list string) []Gate {
	var found []Gate
	for item := range strings.SplitSeq(list, ",") {
		name, value, hasValue := strings.Cut(item, "=")
		if name = strings.Trim(name, blanks+quotes); hasValue && gateName.MatchString(name) {
			found = append(found, Gate{Name: name, Value: literal(value)})
		}
	}
	return found
}

// literal returns "true" or "false", or "" for anything else.
func literal(value string) string {
	value = strings.TrimLeft(value, blanks+quotes)
	if end := strings.IndexAny(value, blanks+quotes); end >= 0 {
		value = value[:end]
	}
	if value = strings.ToLower(value); value == "true" || value == "false" {
		return value
	}
	return ""
}

// FromArgs reads an argv-style list: "--feature-gates=A=true", the two-item
// form "--feature-gates", "A=true", and items that are themselves shell text.
func FromArgs(args []string) []Gate {
	var found []Gate
	for _, h := range scanArgs(args, FromText) {
		h.Index = h.arg
		found = append(found, h.Gate)
	}
	return found
}

// FromText reads free text: shell commands containing --feature-gates, and a
// "featureGates:" YAML block or flow mapping embedded in a string.
func FromText(text string) []Gate {
	if !mentionsGates(text) {
		return nil
	}
	lines := strings.Split(text, "\n")
	found := append(fromShell(text, lines, 0), fromConfig(lines)...)
	slices.SortStableFunc(found, func(a, b Gate) int { return cmp.Compare(a.Index, b.Index) })
	return found
}

// hit is a gate found in one argument; Index is the line within the argument.
type hit struct {
	Gate
	arg    int
	nested bool // found by reading the argument as shell text
}

// scanArgs applies the flag syntax to a list of arguments; readText reads an
// argument that is itself shell text.
func scanArgs(args []string, readText func(string) []Gate) []hit {
	var hits []hit
	add := func(arg int, nested bool, gates []Gate) {
		for _, g := range gates {
			hits = append(hits, hit{g, arg, nested})
		}
	}
	for i := 0; i < len(args); i++ {
		if m := flagWithList.FindStringSubmatch(args[i]); m != nil {
			list, rest := m[1], ""
			if at := nextFlag.FindStringIndex(list); at != nil {
				list, rest = list[:at[0]], list[at[0]:]
			}
			add(i, false, ParseList(list))
			if mentionsGates(rest) {
				add(i, true, readText(rest))
			}
			continue
		}
		if flagAlone.MatchString(args[i]) {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				add(i, false, ParseList(args[i]))
			}
			continue
		}
		if isShellText(args[i]) {
			add(i, true, readText(args[i]))
		}
	}
	return hits
}

func isShellText(arg string) bool {
	return strings.ContainsAny(arg, blanks) && mentionsGates(arg)
}

// mentionsGates accepts the flag with "_" too: Kubernetes components treat the
// two spellings as one.
func mentionsGates(text string) bool {
	return strings.Contains(text, "feature-gates") || strings.Contains(text, "feature_gates") ||
		strings.Contains(text, "featureGates")
}

// fromShell reads the flags of every command. lines is the text split into
// lines, or nil for a quoted part of a larger text.
func fromShell(text string, lines []string, depth int) []Gate {
	if depth == maxQuoting {
		// Without quotes no word contains a blank, so this is the last level.
		text = strings.NewReplacer(`"`, "", `'`, "", `\`, "").Replace(text)
	}
	unwrap := func(word string) []Gate { return fromShell(word, nil, depth+1) }

	var found []Gate
	for _, command := range shellwords.Split(text) {
		args := make([]string, len(command))
		for i, word := range command {
			args[i] = word.Text
		}
		for _, h := range scanArgs(args, unwrap) {
			h.Index += command[h.arg].Line
			if h.nested {
				h.Index = locate(lines, h.Index, h.Name)
			}
			found = append(found, h.Gate)
		}
	}
	return found
}

// locate corrects the line of a gate in a quoted script: removing the quotes
// also removed its continuation lines, so the gate can be further down.
func locate(lines []string, line int, name string) int {
	for i := line; i < min(len(lines), line+maxLineDrift); i++ {
		if strings.Contains(lines[i], name+"=") {
			return i
		}
	}
	return line
}
