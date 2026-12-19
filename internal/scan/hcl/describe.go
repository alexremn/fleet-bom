// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/redact"
)

// maxShown is the longest text of a file that reaches the output, in bytes.
const maxShown = 200

// maxRead is how much of a text is read to show it: more than any address needs.
const maxRead = 16 << 10

// clean makes text of a file fit to show: one line, no placeholder, cut.
func clean(s string) string {
	words := strings.Join(strings.Fields(redact.URLs(s[:min(len(s), maxRead)])), " ")
	return model.ClipRaw(strings.ToValidUTF8(words, ""))
}

func quote(s string) string { return strconv.Quote(clean(s)) }

// describe says why an expression has no static value.
func describe(expr hclsyntax.Expression) string {
	switch e := expr.(type) {
	case *hclsyntax.FunctionCallExpr:
		return e.Name + "() is not evaluated"
	case *hclsyntax.ConditionalExpr:
		return "conditional expression"
	case *hclsyntax.ForExpr, *hclsyntax.TemplateJoinExpr:
		return "for expression"
	case *hclsyntax.SplatExpr:
		return "splat expression"
	case *hclsyntax.ObjectConsExpr, *hclsyntax.TupleConsExpr:
		return "not a single value"
	}
	return "computed value"
}

// references names what an expression refers to, in order: "var.a, local.b".
func references(expr hclsyntax.Expression) string {
	var names []string
	length := 0
	for _, traversal := range expr.Variables() {
		if name := render(traversal); !slices.Contains(names, name) {
			names = append(names, name)
			length += len(name)
		}
		if length > maxShown {
			break
		}
	}
	return clean(strings.Join(names, ", "))
}

// render writes a traversal the way it looks in a file.
func render(traversal hcl.Traversal) string {
	var b strings.Builder
	for _, step := range traversal {
		switch s := step.(type) {
		case hcl.TraverseRoot:
			b.WriteString(s.Name)
		case hcl.TraverseAttr:
			b.WriteString("." + s.Name)
		case hcl.TraverseSplat:
			b.WriteString("[*]")
		case hcl.TraverseIndex:
			key, _ := stepKey(s)
			if s.Key.Type() == cty.String {
				key = quote(key)
			}
			b.WriteString("[" + key + "]")
		}
	}
	return b.String()
}

// stepKey returns the member a traversal step selects.
func stepKey(step hcl.Traverser) (string, bool) {
	switch s := step.(type) {
	case hcl.TraverseAttr:
		return s.Name, true
	case hcl.TraverseIndex:
		if s.Key.IsNull() || !s.Key.IsKnown() {
			return "", false
		}
		switch s.Key.Type() {
		case cty.String:
			return s.Key.AsString(), true
		case cty.Number:
			return s.Key.AsBigFloat().Text('f', -1), true
		}
	}
	return "", false
}

func index(key string) (int, bool) {
	i, err := strconv.Atoi(key)
	return i, err == nil && i >= 0
}

func isNull(expr hclsyntax.Expression) bool {
	literal, ok := expr.(*hclsyntax.LiteralValueExpr)
	return ok && literal.Val.IsNull()
}
