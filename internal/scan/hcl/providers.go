// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"strings"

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
		c := model.New(model.KindProvider, name, "", version.Unknown("no version constraint"))
		c.Raw = x.raw(attr.Expr)
		x.add(c, attr.SrcRange.Filename, attr.SrcRange.Start.Line, "")
	}
}

// providerSource returns the address of a required provider.
func (x *extraction) providerSource(attr *hclsyntax.Attribute) string {
	if o, _ := x.object(attr.Expr); o != nil {
		if source, ok := o.entries["source"]; ok {
			if t := x.text(source.expr); t.why == "" && t.value != "" && !t.isReferenced() {
				return strings.TrimPrefix(strings.ToLower(clean(t.value)), registryHost)
			}
		}
	}
	return "hashicorp/" + attr.Name
}

// providerName returns the address of a provider block by its local name.
func (x *extraction) providerName(local string) string {
	if x.providers == nil {
		x.providers = map[string]string{}
		for _, f := range x.files {
			for _, block := range f.body.Blocks {
				if block.Type != "terraform" {
					continue
				}
				for _, attr := range required(block.Body) {
					x.providers[attr.Name] = x.providerSource(attr)
				}
			}
		}
	}
	if name, ok := x.providers[local]; ok {
		return name
	}
	return "hashicorp/" + local
}

func (x *extraction) provider(name string, v entry) {
	t := x.versionOf(v)
	ver, spec := versionFrom(t, semver, references(v.expr))
	x.addVersion(model.New(model.KindProvider, name, ver, spec), v, t.why)
}
