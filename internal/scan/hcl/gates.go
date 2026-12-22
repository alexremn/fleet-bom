// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"regexp"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/gates"
	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	viaFlag     = "--feature-gates flag"
	viaMap      = "featureGates map"
	viaArgument = "feature-gates argument"

	noteTemplated = "feature gate list is templated"
)

var (
	gateBlock = regexp.MustCompile(`^(?:- )?["']?(?:featureGates|feature[-_]gates)["']?:$`)
	// gateKey is a setting that holds feature gates; a Helm path can also name
	// one gate ("kubelet.featureGates.NodeSwap").
	gateKey  = regexp.MustCompile(`^(?:.*[.\-])?(?:featureGates|feature[-_]gates)(?:\.([A-Za-z0-9]+))?$`)
	gateFlag = regexp.MustCompile(`^--?feature[-_]gates$`)
	// templated is a line whose value the module sets.
	templated = regexp.MustCompile(`\$\{|` + model.Unknown)
	// templatedList is a gate list with an unresolved part or a format() verb.
	templatedList = regexp.MustCompile(`(?:featureGates|feature[-_]gates)["']?\s*[=:\s]\s*\S*(?:` + model.Unknown + `|%[sqv])`)
)

// gatesInBlock looks for feature gates in every expression of a block.
func (x *extraction) gatesInBlock(block *hclsyntax.Block) {
	x.gatesInAttributes(block.Body)
	for _, inner := range block.Body.Blocks {
		x.gatesInBlock(inner)
	}
}

func (x *extraction) gatesInAttributes(body *hclsyntax.Body) {
	for _, attr := range attributesOf(body) {
		if gateKey.MatchString(attr.Name) {
			x.gateSetting(text{value: attr.Name}, "", attr.Expr)
		}
		if x.isUserData || strings.Contains(attr.Name, "user_data") {
			x.gatesInFiles(attr.Expr, map[hclsyntax.Expression]bool{})
		}
		x.gatesIn(attr.Expr)
	}
	// set { name = "controller.featureGates" value = "A=true" }
	if name, value := body.Attributes["name"], body.Attributes["value"]; name != nil && value != nil {
		x.gateSetting(x.text(name.Expr), references(name.Expr), value.Expr)
	}
}

func (x *extraction) gatesIn(expr hclsyntax.Expression) {
	_ = hclsyntax.VisitAll(expr, func(node hclsyntax.Node) hcl.Diagnostics {
		if !x.spend(1) {
			return nil
		}
		switch e := node.(type) {
		case *hclsyntax.TemplateExpr:
			x.gatesInText(e)
		case *hclsyntax.TupleConsExpr:
			x.gatesInArguments(e)
		case *hclsyntax.ObjectConsExpr:
			x.gatesInObject(e)
		}
		return nil
	})
}

// gatesInFiles reads the files that boot scripts are made of, also through
// references and as variables of a template.
func (x *extraction) gatesInFiles(expr hclsyntax.Expression, seen map[hclsyntax.Expression]bool) {
	if seen[expr] || !x.enter() { // a template can insert itself
		return
	}
	defer func() { x.depth-- }()
	seen[expr] = true
	_ = hclsyntax.VisitAll(expr, func(node hclsyntax.Node) hcl.Diagnostics {
		if !x.spend(1) {
			return nil
		}
		switch e := node.(type) {
		case *hclsyntax.ScopeTraversalExpr:
			if target := x.reduce(e).expr; target != hclsyntax.Expression(e) {
				x.gatesInFiles(target, seen)
			}
		case *hclsyntax.FunctionCallExpr:
			if !readsFile(e) {
				return nil
			}
			content, why := x.insert(e, "user data")
			if why != "" {
				x.note(e.Range(), "feature gates of user data not read: "+why)
			} else if content != nil {
				x.gatesIn(content)
				x.gatesInFiles(content, seen)
			}
		}
		return nil
	})
}

// addGate reports a gate. A name that may not be shown is hidden behind refs,
// the references it came through.
func (x *extraction) addGate(g gates.Gate, isShown bool, refs, file string, line int, via string) {
	name := strings.Clone(g.Name)
	if isShown {
		x.add(model.NewGate(name, g.Value), file, line, via)
		return
	}
	if len(name) > maxGateName {
		x.note(hcl.Range{Filename: file, Start: hcl.Pos{Line: line}}, noteNotGate)
		return
	}
	if refs = cmp.Or(refs, aVariable); x.isInserted(file) {
		refs = aVariable
	}
	c := model.NewGate(refs, g.Value)
	c.Raw, c.Hidden = model.ClipRaw(c.Raw), name
	x.add(c, file, line, via)
}

// gatesInText reads a string or heredoc as a whole: a flag can continue after
// an interpolation.
func (x *extraction) gatesInText(e *hclsyntax.TemplateExpr) {
	if x.readAsCode[e] {
		return // the code in it is read by itself
	}
	t, lines := x.template(e)
	if !mentionsGates(t.value) {
		return
	}
	t, lines = x.withoutOwnGates(e, t, lines)
	value, isShown, reasons := t.value, shownGates(t), x.reasons(e)
	text := strings.Split(value, "\n")
	hasMap, last := strings.Contains(value, "featureGates"), -1
	via, isTemplated := "", false // of the line with the number last: one line can have very many gates
	for _, g := range gates.FromText(value) {
		if i := min(g.Index, len(text)-1); i != last {
			last, via, isTemplated = i, viaMap, templated.MatchString(text[i])
			if !hasMap || mentionsFlag(text[i]) {
				via = viaFlag
			}
		}
		line := lines[min(g.Index, len(lines)-1)]
		if g.Value == "" && x.isInserted(e.SrcRange.Filename) && !isTemplated {
			x.note(hcl.Range{Filename: e.SrcRange.Filename, Start: hcl.Pos{Line: line}}, noteInserted)
			continue
		}
		x.addGate(g, isShown(g.Name), reasons[line], e.SrcRange.Filename, line, via)
	}
	for _, i := range templatedLines(text) {
		x.note(hcl.Range{Filename: e.SrcRange.Filename, Start: hcl.Pos{Line: lines[i]}}, noteTemplated)
	}
}

// templatedLines returns the lines on which gates can be missing: a list, or
// an entry of a "featureGates:" block, that is not resolved.
func templatedLines(text []string) []int {
	var found []int
	block := -1 // indentation of the block's key, -1 outside of one
	for i, line := range text {
		content := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		switch {
		case templatedList.MatchString(line), block >= 0 && strings.HasPrefix(content, unresolved) && indent > block:
			found = append(found, i)
		case gateBlock.MatchString(content):
			block = indent
		case content != "" && indent <= block:
			block = -1
		}
	}
	return found
}

func mentionsGates(s string) bool {
	return mentionsFlag(s) || strings.Contains(s, "featureGates")
}

// mentionsFlag accepts both spellings, as the Kubernetes components do.
func mentionsFlag(s string) bool {
	return strings.Contains(s, "feature-gates") || strings.Contains(s, "feature_gates")
}

// withoutOwnGates leaves out inserted values that carry a flag themselves:
// they are reported where they are written.
func (x *extraction) withoutOwnGates(e *hclsyntax.TemplateExpr, t text, lines []int) (text, []int) {
	parts := make([]hclsyntax.Expression, len(e.Parts))
	changed := false
	for i, part := range e.Parts {
		parts[i] = part
		if _, isLiteral := part.(*hclsyntax.LiteralValueExpr); !isLiteral && mentionsGates(x.text(part).value) {
			parts[i] = &hclsyntax.TemplateExpr{SrcRange: part.Range()}
			changed = true
		}
	}
	if !changed {
		return t, lines
	}
	return x.template(&hclsyntax.TemplateExpr{Parts: parts, SrcRange: e.SrcRange})
}

// gatesInArguments reads the two-item form "--feature-gates", "A=true".
func (x *extraction) gatesInArguments(e *hclsyntax.TupleConsExpr) {
	for i := 0; i+1 < len(e.Exprs); i++ {
		if _, isText := e.Exprs[i].(*hclsyntax.TemplateExpr); !isText {
			continue
		}
		if gateFlag.MatchString(x.text(e.Exprs[i]).value) {
			x.gateList(e.Exprs[i+1], viaFlag)
		}
	}
}

// gatesInObject reads { featureGates = ... } and { name = "feature-gates", value = ... }.
func (x *extraction) gatesInObject(e *hclsyntax.ObjectConsExpr) {
	var name, value hclsyntax.Expression
	for _, item := range e.Items {
		key := x.key(item.KeyExpr)
		switch {
		case key.value == "name":
			name = item.ValueExpr
		case key.value == "value":
			value = item.ValueExpr
		case gateKey.MatchString(key.value):
			x.gateSetting(key, references(item.KeyExpr), item.ValueExpr)
		}
	}
	if name != nil && value != nil {
		x.gateSetting(x.text(name), references(name), value)
	}
}

// gateSetting reads the value of a setting if its name is one for gates; refs
// are the references the name came through.
func (x *extraction) gateSetting(name text, refs string, value hclsyntax.Expression) {
	m := gateKey.FindStringSubmatch(name.value)
	if m == nil {
		return
	}
	if m[1] != "" {
		x.gatePair(m[1], strings.Contains(name.own(), m[1]), refs, value)
		return
	}
	o, _ := x.object(value)
	if o == nil {
		x.gateList(value, viaArgument)
		return
	}
	for _, name := range o.names {
		x.gatePair(name, o.computed[name] == "", o.computed[name], o.entries[name].expr)
	}
	for _, e := range o.unnamed {
		x.gatePair(e.name, false, e.refs, e.expr)
	}
	if o.open != "" {
		x.note(value.Range(), noteTemplated)
	}
}

func (x *extraction) gatePair(name string, isShown bool, refs string, value hclsyntax.Expression) {
	rng := value.Range()
	for _, g := range gates.ParseList(name + "=" + x.text(value).value) {
		x.addGate(g, isShown && g.Name == name, refs, rng.Filename, rng.Start.Line, viaMap)
	}
}

// gateList reads "A=true,B=false", or a list of such texts.
func (x *extraction) gateList(value hclsyntax.Expression, via string) {
	if isNull(value) {
		return
	}
	if tuple, ok := x.reduce(value).expr.(*hclsyntax.TupleConsExpr); ok {
		for _, element := range tuple.Exprs {
			x.gateItem(element, via)
		}
		return
	}
	x.gateItem(value, via)
}

func (x *extraction) gateItem(value hclsyntax.Expression, via string) {
	t, rng := x.text(value), value.Range()
	isShown, refs := shownGates(t), references(value)
	for _, g := range gates.ParseList(t.value) {
		x.addGate(g, isShown(g.Name), refs, rng.Filename, rng.Start.Line, via)
	}
	if strings.Contains(t.value, unresolved) {
		x.note(rng, noteTemplated)
	}
}
