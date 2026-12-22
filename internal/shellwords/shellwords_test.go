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
		{"heredoc", "cat <<EOF\na b\nEOF\nc", [][]string{{"cat", "<<EOF"}, {"a", "b"}, {"c"}}},
		{"quote in a heredoc ends with it", "cat <<EOF\nDon't\nEOF\nc 'd'", [][]string{{"cat", "<<EOF"}, {"Dont\n"}, {"c", "d"}}},
		{"heredoc with a quoted end", "cat << 'E F'\na \"b\nE F\nc", [][]string{{"cat", "<<", "E F"}, {"a", "b\n"}, {"c"}}},
		{"indented heredoc", "cat <<-\\EOF\n\tit's\n\tEOF\nc", [][]string{{"cat", "<<-EOF"}, {"its\n"}, {"c"}}},
		{"indented end of a plain heredoc", "cat <<EOF\n EOF\nit's\nEOF\nc", [][]string{{"cat", "<<EOF"}, {"EOF"}, {"its\n"}, {"c"}}},
		{"crlf heredoc", "cat <<EOF\r\nit's\r\nEOF\r\nc", [][]string{{"cat", "<<EOF"}, {"its\r\n"}, {"c"}}},
		{"two heredocs", "a <<A <<B\nit's\nA\n\"\nB\nc", [][]string{{"a", "<<A", "<<B"}, {"its\n"}, {"\n"}, {"c"}}},
		{"heredoc in a heredoc", "<<A\ncat <<B\nit's\nB\nd\nA\nc", [][]string{{"<<A"}, {"cat", "<<B"}, {"its\n"}, {"d"}, {"c"}}},
		{"end of the outer heredoc", "<<A\ncat <<B\nit's\nA\nc", [][]string{{"<<A"}, {"cat", "<<B"}, {"its\n"}, {"c"}}},
		{"rest of the line of a heredoc", "cat <<EOF >x && b\nit's\nEOF", [][]string{{"cat", "<<EOF", ">x"}, {"b"}, {"its\n"}}},
		{"here-string", "a <<<EOF\n'b\nEOF\n' c", [][]string{{"a", "<<<EOF"}, {"b\nEOF\n", "c"}}},
		{"heredoc in quotes", "a '<<EOF'\n'b\nEOF\n' c", [][]string{{"a", "<<EOF"}, {"b\nEOF\n", "c"}}},
		{"shift in arithmetic", "a $((1<<n)) ((x<<n))\nb '\nn\n' c", [][]string{{"a", "$((1<<n))", "((x<<n))"}, {"b", "\nn\n", "c"}}},
		{"heredoc after nested subshells", "((a) | b) <<EOF\nit's\nEOF\nc", [][]string{{"((a)"}, {"b)", "<<EOF"}, {"its\n"}, {"c"}}},
		{"heredoc after arithmetic", "a $((1<<n)) <<EOF\nit's\nEOF\nc", [][]string{{"a", "$((1<<n))", "<<EOF"}, {"its\n"}, {"c"}}},
		{"heredoc without an end", "a $((1<<2)) b\nc", [][]string{{"a", "$((1<<2))", "b"}, {"c"}}},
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
	f.Add("a <<A <<-'B' <<\nit's\nA\n\tB\n<<")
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
