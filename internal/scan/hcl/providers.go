// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

const registryHost = "registry.terraform.io/"

// required returns the entries of the required_providers blocks of a
// terraform block.
func required(body *hclsyntax.Body) []*hclsyntax.Attribute {
	var entries []*hclsyntax.Attribute
	for _, block := range body.Blocks {
		if block.Type == "required_providers" {
			entries = append(entries, attributesOf(block.Body)...)
		}
	}
	return entries
}

// address is the name of a provider. In generated code it can come through a
// reference; then shown takes its place in the output.
type address struct {
	text
	shown string
}

func (x *extraction) requiredProviders(body *hclsyntax.Body) {
	for _, attr := range required(body) {
		name := x.providerSource(attr)
		o, _ := x.object(attr.Expr)
		if o == nil { // aws = "~> 2.0"
			x.provider(name, entry{expr: attr.Expr})
			continue
		}
		if v, ok := o.entries["version"]; ok {
			x.provider(name, v)
			continue
		}
		if c, ok := x.newProvider(name, attr.SrcRange, "", version.Unknown("no version constraint")); ok {
			c.Raw = x.raw(attr.Expr)
			x.add(c, attr.SrcRange.Filename, attr.SrcRange.Start.Line, "")
		}
	}
}

// providerSource returns the address of a required provider.
func (x *extraction) providerSource(attr *hclsyntax.Attribute) address {
	if o, _ := x.object(attr.Expr); o != nil {
		if source, ok := o.entries["source"]; ok {
			t := x.text(source.expr)
			name := text{value: strings.TrimPrefix(strings.ToLower(clean(t.value)), registryHost)}
			switch {
			case t.why == "" && t.value != "" && !t.isReferenced():
				return address{text: name}
			case x.isGenerated && t.why != "":
				return address{text{value: unresolved, why: t.why}, strings.Trim(x.raw(source.expr), `"`)}
			case x.isGenerated && t.value != "":
				return address{referenced(name), strings.Trim(x.raw(source.expr), `"`)}
			}
		}
	}
	return x.defaultAddress(attr.Name, attr.NameRange)
}

// defaultAddress is the address of a provider that has no source.
func (x *extraction) defaultAddress(name string, at hcl.Range) address {
	return address{fromMarked("hashicorp/"+name, ""), strings.Trim(clean(x.resolver.source(at)), `"`)}
}

// providerName returns the address of a provider block by its local name.
func (x *extraction) providerName(local string, at hcl.Range) address {
	if x.providers == nil {
		x.providers = map[string]address{}
		for _, f := range x.files {
			for _, block := range f.body.Blocks {
				if block.Type != "terraform" {
					continue
				}
				for _, attr := range required(block.Body) {
					x.providers[unmark.Replace(attr.Name)] = x.providerSource(attr)
				}
			}
		}
	}
	if name, ok := x.providers[unmark.Replace(local)]; ok {
		return name
	}
	return x.defaultAddress(local, at)
}

func (x *extraction) provider(name address, v entry) {
	t := x.versionOf(v)
	ver, spec := versionFrom(t, semver, references(v.expr))
	if c, ok := x.newProvider(name, v.expr.Range(), ver, spec); ok {
		x.addVersion(c, v, t.why)
	}
}

func (x *extraction) newProvider(name address, at hcl.Range, ver string, spec version.Spec) (c model.Component, ok bool) {
	if strings.Contains(name.value, unresolved) {
		x.note(at, "provider not resolved statically: "+name.shown)
		return c, false
	}
	if c = model.New(model.KindProvider, name.value, ver, spec); name.isReferenced() {
		c = hide(c, name.value, name.shown)
	}
	return c, true
}
