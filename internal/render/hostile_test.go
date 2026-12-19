// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"encoding/csv"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
	"github.com/alexremn/fleet-bom/internal/version"
)

// hostileValues are what a scanned repository may put in a name, a version, a
// path, an owner or anything else that ends up in a report.
var hostileValues = []string{
	"\x1b[31mred\x1b[0m", "\x1b]0;title\x07", "\u009b31m", "del\x7f", "nul\x00",
	"a\u202eb\u2066c\u2069", "a|b`c``d", `back\|slash\`, `a\\|b`, `\| <b>live</b> *e* | \\\| x`, "<script>alert(1)</script>", "[x](https://evil.example)",
	"=cmd()", "+1", "-1", "@team", "\ttab", "\rreturn",
	"one\ntwo", "one\r\ntwo", "%0A", "%0D%0A::error::x", "50%",
	"::error::x", "  ::error::x", "\n::error::x", "\u00a0::error::x", "\u200b::error::x", ":\u200b:error::x",
	"::stop-commands::x", "a::error::x",
	"##[error]x", "a ##[add-mask]x", "#\u200b#\u00ad[error]x", "##", "[error]x", "#", "::",
	"a\u200c\u200d\u200e\u200f\u061c\u2028\u2029\ufeffb", "bad\xff\xfeutf8", "\xc3", "a,b:c",
}

// hostileReport puts one value in every field that comes from a scanned file.
func hostileReport(value string) model.Report {
	r := oneFinding(model.Component{
		Kind: model.KindImage, Name: value, Qualified: value, Version: value, Raw: value, Via: value,
		Source: model.SourceDockerfile, Repo: value, File: value, Owners: []string{value, value},
	})
	r.Findings[0].Reason = value
	r.Findings[0].Note = value
	r.Findings[0].Outcome = version.Possible
	r.Warnings = []model.Warning{
		{Code: model.WarnParse, Repo: value, File: value, Line: 1, Message: value},
		{Code: model.WarnFetch, Repo: value, Message: value},
	}
	return r
}

// ignorable is what .NET's culture-sensitive search, which the runner uses,
// skips: controls, format characters, marks and soft hyphens.
var ignorable = regexp.MustCompile(`[\p{Cc}\p{Cf}\p{Mn}]`)

// startsCommand reports whether the runner would find a command in the line,
// after ActionCommand.TryParseV2 and TryParse in actions/runner.
func startsCommand(line string) bool {
	line = ignorable.ReplaceAllString(line, "")
	if strings.Contains(line, "##[") {
		return true
	}
	return strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "::")
}

var lineEnd = regexp.MustCompile(`\r\n|\r|\n`)

func TestNoValueStartsAWorkflowCommandInHumanOrMarkdown(t *testing.T) {
	for _, format := range []string{"human", "markdown"} {
		for _, value := range hostileValues {
			for _, line := range lineEnd.Split(mustRender(t, format, hostileReport(value), render.Options{Color: true}), -1) {
				if startsCommand(line) {
					t.Errorf("%s: %q gives the line %q", format, value, line)
				}
			}
		}
	}
}

func TestGithubLinesAreExactlyTheCommandsOfTheReport(t *testing.T) {
	command := regexp.MustCompile(`^::(error|warning|notice)(?: ([^:\r\n]*))?::([^\r\n]*)$`)
	property := regexp.MustCompile(`^(file|line|title)=[^,:]+$`)
	for _, value := range hostileValues {
		lines := strings.Split(strings.TrimSuffix(mustRender(t, "github", hostileReport(value), render.Options{}), "\n"), "\n")

		if len(lines) != 4 {
			t.Errorf("%q gives %d lines: %q", value, len(lines), lines)
			continue
		}
		for i, name := range []string{"error", "warning", "warning", "warning"} {
			m := command.FindStringSubmatch(lines[i])
			if m == nil || m[1] != name {
				t.Errorf("%q: line %d is %q, want one %s command", value, i, lines[i], name)
				continue
			}
			if startsCommand(strings.TrimLeft(lines[i], ":")) {
				t.Errorf("%q: line %d holds a second command: %q", value, i, lines[i])
			}
			for p := range strings.SplitSeq(m[2], ",") {
				if m[2] != "" && !property.MatchString(p) {
					t.Errorf("%q: property %q in %q", value, p, lines[i])
				}
			}
		}
	}
}

func TestGithubEscapesAsTheActionsToolkitDoes(t *testing.T) {
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", Version: "50%\r\n26", File: "a,b:c%/x"})

	want := "::error file=a%2Cb%3Ac%25/x,line=1,title=NODE-26-JSON-PARSE::" +
		"api:a,b:c%25/x:1: image node 50%25%0D%0A26 matches NODE-26-JSON-PARSE (confirmed)\n"
	if got := mustRender(t, "github", r, render.Options{}); !strings.HasPrefix(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestControlAndBidiCharactersAreShownAsEscapes(t *testing.T) {
	r := oneFinding(model.Component{
		Kind: model.KindImage, Name: "a\x1bb\u009bc\x7fd\xffe", Version: "1\u202e2\u2066", File: "Dockerfile",
	})
	for _, format := range []string{"human", "markdown", "github"} {
		got := mustRender(t, format, r, render.Options{})
		for _, want := range []string{`a\x1bb\u009bc\x7fd\xffe`, `1\u202e2\u2066`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s lacks %s:\n%s", format, want, got)
			}
		}
	}
}

func TestTextFormatsHoldOnlyGraphicCharactersAndValidUTF8(t *testing.T) {
	isUnsafe := func(r rune) bool { return r != '\n' && !unicode.IsGraphic(r) }
	for _, format := range render.Formats {
		for _, value := range hostileValues {
			got := mustRender(t, format, hostileReport(value), render.Options{})
			if !utf8.ValidString(got) {
				t.Errorf("%s: %q gives invalid UTF-8", format, value)
			}
			isText := format == "human" || format == "markdown" || format == "github"
			if i := strings.IndexFunc(got, isUnsafe); isText && i >= 0 {
				t.Errorf("%s: %q leaves an invisible character in %q", format, value, got[i:])
			}
		}
	}
}

func TestNoValueAddsALineToHumanOrMarkdown(t *testing.T) {
	for _, format := range []string{"human", "markdown"} {
		want := strings.Count(mustRender(t, format, hostileReport("x"), render.Options{}), "\n")
		for _, value := range hostileValues {
			if got := strings.Count(mustRender(t, format, hostileReport(value), render.Options{}), "\n"); got != want {
				t.Errorf("%s: %q gives %d lines, want %d", format, value, got, want)
			}
		}
	}
}

func TestMarkdownKeepsValuesInsideCodeSpansAndCells(t *testing.T) {
	r := oneFinding(model.Component{
		Kind: model.KindImage, Name: "a|b", Version: "c`d``e", File: "`x", Via: "one\ntwo", Owners: []string{"@acme/team"},
	})
	r.Findings[0].Note = "*a* _b_ [c](d) <e> #f `g` | \\<h>"

	want := "| confirmed | `` api:`x:1 `` | image `a\\|b` | ``` c`d``e ``` | `@acme/team` | " +
		"`one two`; \\*a\\* \\_b\\_ \\[c\\](d) \\<e\\> \\#f \\`g\\` \\| \\\\\\<h\\> |\n"
	if got := mustRender(t, "markdown", r, render.Options{}); !strings.Contains(got, want) {
		t.Errorf("got\n%s\nwant the row\n%s", got, want)
	}
}

func TestMarkdownBackslashBeforeAPipeCannotEndACell(t *testing.T) {
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", Version: `a\|b\\|c\d`, File: "Dockerfile"})

	want := "| `a\\x5c\\|b\\\\x5c\\|c\\d` |"
	if got := mustRender(t, "markdown", r, render.Options{}); !strings.Contains(got, want) {
		t.Errorf("got\n%s\nwant the cell\n%s", got, want)
	}
}

func TestPrintableKeepsGraphicTextAndEscapesTheRest(t *testing.T) {
	for value, want := range map[string]string{
		"plain файл \u00a0 \"q\" \\": "plain файл \u00a0 \"q\" \\",
		"\x1b[0m\t\r\n":              `\x1b[0m\t\r\n`,
		"a\u200b\u200f\u061c\ufeffb": `a\u200b\u200f\u061c\ufeffb`,
		"\u2028\u2029\u0085\xff":     `\u2028\u2029\u0085\xff`,
		"##[error]x":                 `##\x5berror]x`,
	} {
		if got := render.Printable(value); got != want {
			t.Errorf("Printable(%q) = %s, want %s", value, got, want)
		}
	}
}

func TestMarkdownReferenceCannotLeaveItsLink(t *testing.T) {
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", File: "Dockerfile"})
	r.Findings[0].Rule = &model.Rule{ID: "X", References: []string{"https://example.com/a_b?c=<d> e\n##[error]"}}

	want := "- <https://example.com/a_b?c=%3Cd%3E%20e%0A##%5Berror]>\n"
	if got := mustRender(t, "markdown", r, render.Options{}); !strings.Contains(got, want) {
		t.Errorf("got\n%s\nwant the line\n%s", got, want)
	}
}

func TestCSVCellThatLooksLikeAFormulaIsQuoted(t *testing.T) {
	for value, want := range map[string]string{
		"=cmd()": "'=cmd()", "+1": "'+1", "-1": "'-1", "@team": "'@team", "\ttab": "'\ttab", "\rreturn": "'\rreturn",
		"1=1": "1=1", "one\ntwo": "one\ntwo", "bad\xff": "bad\uFFFD",
	} {
		r := hostileReport(value)
		r.Findings[0].Component.Owners = []string{value}
		records, err := csv.NewReader(strings.NewReader(mustRender(t, "csv", r, render.Options{}))).ReadAll()
		if err != nil {
			t.Fatalf("%q: %v", value, err)
		}
		for _, column := range []int{4, 5, 8, 9, 10, 11, 13, 14, 15} {
			if got := records[1][column]; got != want {
				t.Errorf("%q in column %s gives %q, want %q", value, records[0][column], got, want)
			}
		}
	}
}

func TestJSONKeepsHostileValuesAsData(t *testing.T) {
	for _, value := range hostileValues {
		doc := decode(t, mustRender(t, "json", hostileReport(value), render.Options{}))
		want := string([]rune(value)) // what an invalid byte becomes
		if got := doc["findings"].([]any)[0].(map[string]any)["raw"]; got != want {
			t.Errorf("%q reads back as %q", value, got)
		}
	}
	if strings.ContainsAny(mustRender(t, "json", hostileReport("<&>"), render.Options{}), "<&>") {
		t.Error("HTML characters are not escaped")
	}
}

// A name from a variable file may be a secret: it serves the match only.
func TestHiddenNameIsInNoOutput(t *testing.T) {
	const canary = "canary-7f3a"
	shown := model.Component{
		Kind: model.KindImage, Name: "${var.b}", Qualified: "${var.b}", Version: "1.4.0", Raw: "var.b", File: "main.tf",
	}
	hidden := shown
	hidden.Hidden = "ghcr.io/acme/" + canary

	for _, format := range render.Formats {
		got := mustRender(t, format, oneFinding(hidden), render.Options{})
		if strings.Contains(got, canary) {
			t.Errorf("%s shows the hidden name:\n%s", format, got)
		}
		// The same bytes: not even a hash of the name, which could be guessed.
		if got != mustRender(t, format, oneFinding(shown), render.Options{}) {
			t.Errorf("%s depends on the hidden name", format)
		}
	}
	data, err := json.Marshal(oneFinding(hidden))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), canary) || strings.Contains(string(data), `"Hidden"`) {
		t.Errorf("json.Marshal writes the hidden name: %s", data)
	}
}

func TestSARIFMessageCannotHoldALink(t *testing.T) {
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", Version: `[x](https://evil)\`, File: "Dockerfile"})

	got := sarifRuns(t, r)[0].Results[0].Message.Text

	if want := `image node \[x\](https://evil)\\ matches NODE-26-JSON-PARSE (confirmed)`; got != want {
		t.Errorf("message = %s, want %s", got, want)
	}
}

func TestSARIFStaysValidJSONForHostileValues(t *testing.T) {
	for _, value := range hostileValues {
		if !json.Valid([]byte(mustRender(t, "sarif", hostileReport(value), render.Options{}))) {
			t.Errorf("%q gives invalid JSON", value)
		}
	}
}
