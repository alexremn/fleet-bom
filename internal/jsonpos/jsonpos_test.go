// SPDX-License-Identifier: Apache-2.0

package jsonpos_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
)

// render writes "path=text@line" for every scalar.
func render(t *testing.T, doc string) []string {
	t.Helper()
	values, err := jsonpos.Scalars([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range values {
		out = append(out, fmt.Sprintf("%s=%s@%d", strings.Join(v.Path, "/"), v.Text, v.Line))
	}
	return out
}

func TestScalarsHaveTheirPathAndLine(t *testing.T) {
	doc := "{\n" +
		"\t\"name\": \"web\",\n" +
		"\t\"engines\": {\n" +
		"\t\t\"node\":\n" +
		"\t\t\t\">=26.0.0 <27\"\n" +
		"\t},\n" +
		"\t\"list\": [1.50, true, {\"image\": \"node:26\"},\n" +
		"\t\t[false], null],\n" +
		"\t\"port\": 8080\n" +
		"}\n"
	want := []string{
		"name=web@2", "engines/node=>=26.0.0 <27@5", "list/[]=1.50@7", "list/[]=true@7", "list/[]/image=node:26@7",
		"list/[]/[]=false@8", "port=8080@9",
	}
	if got := render(t, doc); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestPathsDoNotShareMemoryBetweenSiblings(t *testing.T) {
	want := []string{"a/b/c=1@1", "a/b/d=2@1", "a/e=3@1", "f=4@1", "g/h/i/j=5@1", "g/h/i/k=6@1"}
	if got := render(t, `{"a":{"b":{"c":1,"d":2},"e":3},"f":4,"g":{"h":{"i":{"j":5,"k":6}}}}`); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestEscapesThatYAMLRejectsAreRead(t *testing.T) {
	want := []string{"a=x/y@1", "b=😀@2"}
	if got := render(t, `{"a": "x\/y",`+"\n"+`"b": "\ud83d\ude00"}`); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestTopLevelArrayAndScalar(t *testing.T) {
	if got := render(t, "[\n{\"image\": \"a\"},\n{\"image\": \"b\"}]"); !reflect.DeepEqual(got, []string{"[]/image=a@2", "[]/image=b@3"}) {
		t.Errorf("got %q", got)
	}
	if got := render(t, "\n42\n"); !reflect.DeepEqual(got, []string{"=42@2"}) {
		t.Errorf("got %q", got)
	}
}

func TestByteOrderMarkIsSkipped(t *testing.T) {
	if got := render(t, "\ufeff{\"a\": 1}"); !reflect.DeepEqual(got, []string{"a=1@1"}) {
		t.Errorf("got %q", got)
	}
}

func TestMalformedDocumentReportsItsLine(t *testing.T) {
	for _, tc := range []struct {
		name, doc string
		line      int
	}{
		{"trailing comma", "{\n\"a\": 1,\n}", 3},
		{"missing colon", "{\n\"a\" 1}", 2},
		{"truncated", "{\n\"a\": [1,\n2", 3},
		{"second document", "{}\n{}", 2},
		{"empty", "", 1},
		{"comment", "{\n// x\n}", 2},
		{"too deep", strings.Repeat("[", 5000) + strings.Repeat("]", 5000), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values, err := jsonpos.Scalars([]byte(tc.doc))
			var syntax *jsonpos.SyntaxError
			if !errors.As(err, &syntax) {
				t.Fatalf("got %v, %v", values, err)
			}
			if syntax.Line != tc.line || syntax.Error() == "" {
				t.Errorf("line %d (%v), want %d", syntax.Line, syntax, tc.line)
			}
		})
	}
}
