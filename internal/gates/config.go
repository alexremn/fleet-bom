// SPDX-License-Identifier: Apache-2.0

package gates

import (
	"regexp"
	"strings"
)

var (
	// configKey finds the key and what follows it on the line, also in JSON.
	configKey = regexp.MustCompile(`(?:^|[\s{,])(["']?-{0,2}(?:featureGates|feature[-_]gates)["']?)\s*:(.*)$`)
	// namedArg and argValue are the two lines of a kubeadm v1beta4 extraArgs entry.
	namedArg = regexp.MustCompile(`^\s*(?:-\s+)?name:\s*["']?-{0,2}feature[-_]gates["']?\s*$`)
	argValue = regexp.MustCompile(`^\s*value:(.*)$`)
)

// fromConfig finds feature gates in YAML or JSON configuration embedded in a
// text. The text around it is arbitrary, so it is read line by line; a gate
// map is flat, one "Name: bool" pair per line or per flow-mapping item.
func fromConfig(lines []string) []Gate {
	var found []Gate
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if isComment(line) {
			continue
		}
		if namedArg.MatchString(line) && i+1 < len(lines) {
			if m := argValue.FindStringSubmatch(lines[i+1]); m != nil {
				found = append(found, at(i+1, ParseList(m[1]))...)
			}
			continue
		}
		m := configKey.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		column, value := m[2], strings.TrimSpace(line[m[4]:m[5]])
		var gates []Gate
		next := i + 1
		switch {
		case value == "" || value[0] == '#':
			gates, next = blockMapping(lines, i+1, column)
		case value[0] == '{':
			gates, next = flowMapping(lines, i, value[1:])
		default:
			gates = at(i, ParseList(value))
		}
		found = append(found, gates...)
		i = next - 1
	}
	return found
}

// blockMapping reads the lines indented deeper than column, up to another
// gate map. It returns the first line it did not use.
func blockMapping(lines []string, first, column int) (found []Gate, next int) {
	for i := first; i < len(lines); i++ {
		line := lines[i]
		if isComment(line) || strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent <= column || configKey.MatchString(line) {
			return found, i
		}
		found = append(found, at(i, pair(line))...)
	}
	return found, len(lines)
}

// flowMapping reads the items after "{" up to the closing brace, which may be
// on a later line. It returns the first line it did not use.
func flowMapping(lines []string, first int, rest string) (found []Gate, next int) {
	for i := first; ; rest = lines[i] {
		items, _, closed := strings.Cut(rest, "}")
		for item := range strings.SplitSeq(items, ",") {
			found = append(found, at(i, pair(item))...)
		}
		if i++; closed || i == len(lines) || configKey.MatchString(lines[i]) {
			return found, i
		}
	}
}

// pair reads one "Name: value" entry.
func pair(text string) []Gate {
	name, value, ok := strings.Cut(text, ":")
	if name = strings.Trim(name, blanks+quotes); !ok || !gateName.MatchString(name) {
		return nil
	}
	return []Gate{{Name: name, Value: literal(value)}}
}

func at(line int, gates []Gate) []Gate {
	for i := range gates {
		gates[i].Index = line
	}
	return gates
}

func isComment(line string) bool { return strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") }
