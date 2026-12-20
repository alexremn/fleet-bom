// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

const (
	// unresolved stands for a part of a value that is not known.
	unresolved = model.Unknown
	// reasonChoice is the Spec reason of one value out of several.
	reasonChoice = "depends on a condition or a function"

	// reasonHidden is why an image whose text is known is not reported.
	reasonHidden = "its name is too long or not an ordinary one, not shown"

	imageURIKey = "image_uri"
)

// image reports every image an expression can name. An unresolved one is a note
// only where it must be a container: elsewhere "image" can be a disk image.
func (x *extraction) image(s imageSetting) {
	for _, ref := range x.choices(s.value) {
		if !ref.sure && x.written[ref.expr] {
			continue // a loop over values that are reported where they are written
		}
		t, at, shown, refs := ref.text, s.value.expr, x.reference(s.value.expr), references(s.value.expr)
		if _, tag := cutTag(t.value); tag == "" && s.tag.expr != nil {
			t, at = withTag(t, x.versionOf(s.tag)), s.tag.expr
			shown = model.ClipRaw(shown + ":" + x.raw(at))
			refs = strings.TrimPrefix(strings.TrimSuffix(refs+", "+references(at), ", "), ", ")
		}
		if !s.accepts(t.value) {
			continue
		}
		rng := at.Range()
		c, ok := x.newImage(t, rng.Filename, shown, refs)
		if !ok {
			if s.notes {
				x.note(rng, "image not resolved statically: "+shown+": "+cmp.Or(t.why, reasonHidden))
			}
			continue
		}
		if !ref.sure {
			c.Spec = version.Unknown(reasonChoice)
		}
		if (ref.sure || t.why != "") && !x.isInserted(rng.Filename) && !x.variableFiles[rng.Filename] { // else several images can share one expression
			c.Raw = shown
		}
		if ref.expr == s.value.expr {
			x.written[ref.expr] = true
		}
		x.add(c, rng.Filename, rng.Start.Line, cmp.Or(t.why, refs))
	}
}

// setting reads an argument or object member that names an image. It returns
// false for any other, also for an "image" that is itself an object.
func (w *imageWalk) setting(name string, v entry, member func(string) (entry, bool)) bool {
	s, ok := w.imageSettingOf(name, v, member)
	if !ok {
		return false
	}
	switch e := w.x.reduce(v.expr).expr.(type) {
	case *hclsyntax.ObjectConsExpr, *hclsyntax.TupleConsExpr, *hclsyntax.ForExpr:
		return false
	case *hclsyntax.LiteralValueExpr:
		if e.Val.Type() != cty.String {
			return true
		}
	}
	w.found++
	w.x.image(s)
	return true
}

// imagesOf returns the walk that looks for images in arguments of any kind.
// It visits a shared local once.
func (x *extraction) imagesOf(notes bool) *imageWalk {
	if notes {
		return x.anywhere[1]
	}
	return x.anywhere[0]
}

// argument looks for images in one argument of a resource or module.
func (w *imageWalk) argument(name string, v entry, s settings) {
	member := func(name string) (entry, bool) {
		v, ok := s[name]
		return v, ok
	}
	if name != definitionsKey && !w.setting(name, v, member) {
		w.walk(v.expr, v.expr.Range(), anything)
	}
}

// body looks for images in the arguments of a block and of all blocks in it.
func (w *imageWalk) body(body *hclsyntax.Body) {
	for _, attr := range attributesOf(body) {
		if !isNull(attr.Expr) {
			w.argument(attr.Name, entry{expr: attr.Expr}, nil)
		}
	}
	for _, block := range body.Blocks {
		each := block.Body.Attributes["for_each"]
		if block.Type != "dynamic" || len(block.Labels) != 1 || each == nil {
			w.body(block.Body)
			continue
		}
		name := block.Labels[0]
		if attr := block.Body.Attributes["iterator"]; attr != nil {
			name = strings.Trim(w.x.resolver.source(attr.Expr.Range()), `"`)
		}
		w.x.loop(name, iterator{each.Expr, 2}, func() { w.body(block.Body) })
	}
}

// loop runs read with the variable of a loop in scope.
func (x *extraction) loop(name string, loop iterator, read func()) {
	outer, shadowed := x.iterators[name]
	x.iterators[name] = loop
	read()
	if shadowed {
		x.iterators[name] = outer
	} else {
		delete(x.iterators, name)
	}
}
