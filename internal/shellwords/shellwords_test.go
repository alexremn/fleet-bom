// SPDX-License-Identifier: Apache-2.0

package shellwords_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/shellwords"
)

func texts(script string) [][]string {
	var out [][]string
	for _, command := range shellwords.Split(script) {
		var words []string
		for _, w := range command {
			words = append(words, w.Text)
		}
		out = append(out, words)
	}
	return out
}

func TestSplitIntoCommandsAndWords(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		want         [][]string
	}{
		{"empty", "", nil},
		{"blank", " \t\n\n ", nil},
		{"words", "apk add  --no-cache\tnodejs", [][]string{{"apk", "add", "--no-cache", "nodejs"}}},
		{"newline", "a b\nc", [][]string{{"a", "b"}, {"c"}}},
		{"crlf", "a b\r\nc\r\n", [][]string{{"a", "b"}, {"c"}}},
		{"separators", "a;b && c||d | e & f", [][]string{{"a"}, {"b"}, {"c"}, {"d"}, {"e"}, {"f"}}},
		{"separators glued", "a&&b;;c", [][]string{{"a"}, {"b"}, {"c"}}},
		{"separators in quotes", `a "b;c" 'd && e' f\;g`, [][]string{{"a", "b;c", "d && e", "f;g"}}},
		{"single quotes are literal", `a 'b\n"c"$d'`, [][]string{{"a", `b\n"c"$d`}}},
		{"double quotes", `a "b \"c\" \\ \$d \n 'e'"`, [][]string{{"a", `b "c" \ $d \n 'e'`}}},
		{"quotes inside a word", `--x="a b"c'd e'`, [][]string{{"--x=a bcd e"}}},
		{"empty quotes are a word", `a "" ''`, [][]string{{"a", "", ""}}},
		{"escaped space", `a\ b c`, [][]string{{"a b", "c"}}},
		{"escaped quote", `it\'s here`, [][]string{{"it's", "here"}}},
		{"continuation", "apk add \\\n  nodejs \\\r\n  php", [][]string{{"apk", "add", "nodejs", "php"}}},
		{"continuation inside a word", "no\\\nde", [][]string{{"node"}}},
		{"continuation in double quotes", "\"a\\\nb\"", [][]string{{"ab"}}},
		{"newline in quotes", "'a\nb' c", [][]string{{"a\nb", "c"}}},
		{"comment", "a # b 'c\nd", [][]string{{"a"}, {"d"}}},
		{"comment line", "# a\nb", [][]string{{"b"}}},
		{"comment after separator", "a;#b\nc", [][]string{{"a"}, {"c"}}},
		{"hash inside a word", "a#b 'c'#d", [][]string{{"a#b", "c#d"}}},
		{"no expansion", "a $B ${C} *.x $(d)", [][]string{{"a", "$B", "${C}", "*.x", "$(d)"}}},
		{"unterminated quote keeps the rest", "a 'b c\nd", [][]string{{"a", "b c\nd"}}},
		{"trailing backslash", `a b\`, [][]string{{"a", `b\`}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := texts(tc.script); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWordsKnowTheLineTheyStartOn(t *testing.T) {
	script := "apk add \\\n  nodejs \\\n  # gone\nkubelet 'x\ny' z\n\n\"q\\\nr\" s no\\\nde t"
	want := []shellwords.Word{
		{Text: "apk", Line: 0}, {Text: "add", Line: 0}, {Text: "nodejs", Line: 1},
		{Text: "kubelet", Line: 3}, {Text: "x\ny", Line: 3}, {Text: "z", Line: 4},
		{Text: "qr", Line: 6}, {Text: "s", Line: 7}, {Text: "node", Line: 7}, {Text: "t", Line: 8},
	}
	var got []shellwords.Word
	for _, command := range shellwords.Split(script) {
		got = append(got, command...)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func FuzzSplit(f *testing.F) {
	f.Add("a 'b\\\n\"c\" # d\r\ne && f\\")
	f.Fuzz(func(t *testing.T, script string) {
		for _, command := range shellwords.Split(script) {
			if len(command) == 0 {
				t.Fatal("empty command")
			}
			for _, w := range command {
				if w.Line < 0 || w.Line > strings.Count(script, "\n") {
					t.Fatalf("line %d outside of the script", w.Line)
				}
			}
		}
	})
}
