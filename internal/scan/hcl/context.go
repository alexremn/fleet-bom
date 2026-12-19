// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"path"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// definitions maps "var.name" and "local.name" to the expression that gives
// the value.
type definitions map[string]hclsyntax.Expression

// variableSet is one way to call a module.
type variableSet struct {
	name      string                 // path of the -var-file from the module; "" for the automatic set
	overrides definitions            // what the -var-file changes
	fromFiles []hclsyntax.Expression // values that come from variable files
}

// variableSets returns the definitions of the module with the set Terraform
// uses by itself (defaults, then terraform.tfvars and *.auto.tfvars of the
// module directory), and one more set per other variable file.
func variableSets(files, varFiles []file) (definitions, []variableSet) {
	defs := definitions{}
	for _, overriding := range []bool{false, true} {
		for _, f := range files {
			if isOverride(f.path) == overriding {
				defs.declare(f)
			}
		}
	}
	// In the order Terraform loads them: terraform.tfvars, terraform.tfvars.json,
	// then *.auto.tfvars and *.auto.tfvars.json by name.
	var first, automatic, others []file
	dir := path.Dir(files[0].path)
	for _, f := range varFiles {
		switch name := path.Base(f.path); {
		case path.Dir(f.path) != dir: // never loaded without -var-file
			others = append(others, f)
		case name == "terraform.tfvars" || name == "terraform.tfvars.json":
			first = append(first, f)
		case strings.HasSuffix(name, ".auto.tfvars") || strings.HasSuffix(name, ".auto.tfvars.json"):
			automatic = append(automatic, f)
		default:
			others = append(others, f)
		}
	}
	base := variableSet{overrides: definitions{}}
	for _, f := range slices.Concat(first, automatic) { // each in name order
		base.fromFiles = append(base.fromFiles, defs.assign(f)...)
	}
	sets := []variableSet{base}
	for _, f := range others {
		set := variableSet{name: strings.TrimPrefix(f.path, dir+"/"), overrides: definitions{}}
		set.fromFiles = set.overrides.assign(f)
		sets = append(sets, set)
	}
	return defs, sets
}

func isOverride(name string) bool {
	stem := strings.TrimSuffix(path.Base(name), path.Ext(name))
	return stem == "override" || strings.HasSuffix(stem, "_override")
}

// declare adds the variables and locals of a file. An .hcl file has locals only.
func (d definitions) declare(f file) {
	for _, block := range f.body.Blocks {
		switch {
		case block.Type == "locals":
			for name, attr := range block.Body.Attributes {
				d["local."+name] = attr.Expr
			}
		case block.Type == "variable" && len(block.Labels) == 1 && !isStandalone(f):
			if attr := block.Body.Attributes["default"]; attr != nil {
				d["var."+block.Labels[0]] = attr.Expr
			}
		}
	}
}

// assign sets the variables of a variable file and returns their values.
func (d definitions) assign(f file) []hclsyntax.Expression {
	attrs := attributesOf(f.body)
	values := make([]hclsyntax.Expression, len(attrs))
	for i, attr := range attrs {
		d["var."+attr.Name] = attr.Expr
		values[i] = attr.Expr
	}
	return values
}
