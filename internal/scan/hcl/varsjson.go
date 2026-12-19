// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"errors"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/json"
	"github.com/zclconf/go-cty/cty"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
)

// parseJSON reads a *.tfvars.json file into the same tree as a *.tfvars file.
func parseJSON(src []byte, name string) (body *hclsyntax.Body, line int, problem string) {
	// Also rejects deep nesting, for which the HCL parser has no limit.
	if _, err := jsonpos.Scalars(src); err != nil {
		var syntax *jsonpos.SyntaxError
		if errors.As(err, &syntax) {
			line = syntax.Line
		}
		return nil, line, "not valid JSON, or nested too deeply"
	}
	parsed, diags := json.Parse(src, name)
	if !diags.HasErrors() {
		var attrs hcl.Attributes
		if attrs, diags = parsed.Body.JustAttributes(); !diags.HasErrors() {
			body = &hclsyntax.Body{Attributes: hclsyntax.Attributes{}}
			for key, attr := range attrs {
				body.Attributes[key] = &hclsyntax.Attribute{Name: key, Expr: nativeExpr(attr.Expr), SrcRange: attr.Range}
			}
			return body, 0, ""
		}
	}
	line, problem = firstError(diags)
	return nil, line, problem
}

// nativeExpr converts a JSON value. Strings in variable files are not templates.
func nativeExpr(expr hcl.Expression) hclsyntax.Expression {
	rng := expr.Range()
	if pairs, diags := hcl.ExprMap(expr); !diags.HasErrors() {
		o := &hclsyntax.ObjectConsExpr{SrcRange: rng}
		for _, pair := range pairs {
			o.Items = append(o.Items, hclsyntax.ObjectConsItem{KeyExpr: nativeExpr(pair.Key), ValueExpr: nativeExpr(pair.Value)})
		}
		return o
	}
	if items, diags := hcl.ExprList(expr); !diags.HasErrors() {
		tuple := &hclsyntax.TupleConsExpr{SrcRange: rng}
		for _, item := range items {
			tuple.Exprs = append(tuple.Exprs, nativeExpr(item))
		}
		return tuple
	}
	value, _ := expr.Value(nil)
	if value.Type() == cty.String && !value.IsNull() && value.IsKnown() {
		return plainText(value.AsString(), rng)
	}
	return &hclsyntax.LiteralValueExpr{Val: value, SrcRange: rng}
}
