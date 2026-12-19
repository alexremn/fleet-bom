// SPDX-License-Identifier: Apache-2.0

package dockerfile

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/shell"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	// maxValue bounds a word and its expansion: ARGs that repeat each other
	// grow exponentially.
	maxValue = 8 << 10
	// maxWork bounds what one file can cost beyond its own length: expanded
	// text, stage names tried, lines searched. When it is used up, variables
	// stay unknown and packages get the line of their command.
	maxWork = 64 << 20
)

var (
	variable = regexp.MustCompile(`\$\{[^}]*\}?|\$\w+`)
	pattern  = regexp.MustCompile(`\$\{\w+[#%/]`)
	fallback = regexp.MustCompile(`\$\{(\w+)(:?-)`)
)

// env implements shell.EnvGetter.
type env map[string]string

func (e env) Get(name string) (string, bool) {
	value, found := e[name]
	return value, found
}

func (e env) Keys() []string { return slices.Sorted(maps.Keys(e)) }

// layer is an environment on top of another one. Copying the variables of a
// stage for every RUN would cost the product of the two.
type layer struct {
	env
	below shell.EnvGetter
}

func (l layer) Get(name string) (string, bool) {
	if value, found := l.env[name]; found {
		return value, true
	}
	return l.below.Get(name)
}

// expansion is a word with its variables replaced.
type expansion struct {
	text     string   // what has no value is model.Unknown
	named    string   // text with every ":-" fallback taken, also inside a stage
	used     []string // variables with a value
	missing  []string // variables without one
	fallback []string // variables without one whose ":-" fallback was taken
}

// spend takes work from the budget of the file and reports whether it had it.
func (f *file) spend(work int) bool {
	f.work += work
	return f.work <= maxWork
}

func (f *file) expand(lex *shell.Lex, word string, vars shell.EnvGetter) expansion {
	if len(word) > maxValue {
		return expansion{text: model.Unknown}
	}
	rejected := expansion{text: strings.Trim(variable.ReplaceAllString(word, model.Unknown), `"'`)}
	rejected.named = rejected.text
	work := 0
	if pattern.MatchString(word) {
		work = len(word) * maxValue
	}
	if strings.Contains(word, "$") && !f.spend(work) {
		return rejected
	}
	first, err := lex.ProcessWordWithMatches(word, vars)
	if err != nil { // "${V:0:2}" and other syntax Docker does not know
		return rejected
	}
	x := expansion{text: first.Result, named: first.Result, used: slices.Sorted(maps.Keys(first.Matched))}
	if len(first.Unmatched) > 0 {
		marked := layer{env: env{}, below: vars}
		for name := range first.Unmatched {
			marked.env[name] = model.Unknown
		}
		named, err := lex.ProcessWordWithMatches(takeFallbacks(word, first.Unmatched), marked)
		if err != nil {
			return rejected
		}
		second := named
		if f.inStage { // the base image can set the variable
			if second, err = lex.ProcessWordWithMatches(word, marked); err != nil {
				return rejected
			}
		}
		x.text, x.named = second.Result, named.Result
		for _, name := range slices.Sorted(maps.Keys(first.Unmatched)) {
			if _, isMarked := second.Matched[name]; isMarked {
				x.missing = append(x.missing, name)
			} else {
				x.fallback = append(x.fallback, name)
			}
		}
	}
	if !f.spend(max(0, len(x.text)+len(x.named)-2*len(word))) || len(x.text) > maxValue || len(x.named) > maxValue {
		return rejected
	}
	return x
}

// takeFallbacks renames the variables of "${NAME:-value}" that have no value,
// so that they stay unset while NAME is marked as unknown everywhere else.
func takeFallbacks(word string, unset map[string]struct{}) string {
	return fallback.ReplaceAllStringFunc(word, func(opening string) string {
		parts := fallback.FindStringSubmatch(opening)
		if _, found := unset[parts[1]]; !found {
			return opening
		}
		return "${_" + parts[2]
	})
}

// via names the arguments the word was made of.
func (x expansion) via() string {
	var parts []string
	for _, name := range x.used {
		parts = append(parts, "ARG "+name)
	}
	for _, name := range x.missing {
		parts = append(parts, "ARG "+name+" has no default")
	}
	for _, name := range x.fallback {
		parts = append(parts, "fallback of "+name)
	}
	return strings.Join(parts, ", ")
}
