// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
)

const commandQuery = "query"

func (c *cli) queryCommand() *cobra.Command {
	var (
		src      sourceFlags
		catalogs []string
		output   string
	)
	cmd := &cobra.Command{
		Use:   commandQuery + " <expression> [paths...]",
		Short: "Report every place that uses one component",
		Long: `Search directories (default: the current one) without writing a rule. The
expression is [kind:]name[@versions] or the ID of an advisory. Quote it: the
shell reads < and > as redirections.

Kinds: ` + kindList() + `.

Exit codes: 0 no match, 2 at least one, 1 error or incomplete scan.`,
		Example: `  fleet-bom query "node@>=26.0.0 <26.15.1" ./repos
  fleet-bom query "image:node@26.*" ./repos
  fleet-bom query "k8s-feature-gate:DisableCloudProviders" ./repos
  fleet-bom query K8S-1.38-REMOVED-GATES ./repos`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := request{command: commandQuery, query: args[0], output: output}
			err := checkOutput(output)
			if err != nil {
				return err
			}
			if req.source, err = src.source(cmd, args[1:]); err != nil {
				return err
			}
			rules, err := loadRules(catalogs)
			if err != nil {
				return err
			}
			if req.rules, err = catalog.ParseQuery(args[0], rules); err != nil {
				return err
			}
			return c.report(cmd.Context(), req)
		},
	}
	addCatalogFlag(cmd, &catalogs)
	src.add(cmd)
	addOutputFlag(cmd, &output)
	return cmd
}

func kindList() string {
	names := make([]string, len(model.Kinds))
	for i, kind := range model.Kinds {
		names[i] = string(kind)
	}
	return strings.Join(names, ", ")
}

// explainNoMatch says how many components have the name of a query that found
// nothing, so that a wrong kind or a range that is too narrow does not read as
// "not used".
func (c *cli) explainNoMatch(rule *model.Rule, comps []model.Component) {
	if rule.Source != "query" {
		return // an advisory of the catalog
	}
	name := rule.Matchers[0].Names[0]
	if named := withName(comps, name); len(named) > 0 {
		c.logf("note: %s named %q, but not with the kind and version of the query: %s",
			render.Plural(len(named), "component is", "components are"), name, countKinds(named))
		return
	}
	text := fmt.Sprintf("note: no component is named %q", name)
	if !strings.Contains(name, "/") {
		example := "actions/checkout"
		if named := withName(comps, "*/"+name); len(named) > 0 {
			example = named[0].Component.Name
		}
		text += "; GitHub Actions and Terraform providers are named owner/name, for example " + example
	}
	c.logf("%s", text)
}

// withName selects components by name alone: any kind, any version.
func withName(comps []model.Component, name string) []model.Finding {
	return catalog.Match([]*model.Rule{{Matchers: []model.Matcher{{Names: []string{name}}}}}, comps)
}

// countKinds is "2 image, 1 runtime".
func countKinds(findings []model.Finding) string {
	var parts []string
	for _, kind := range model.Kinds {
		n := 0
		for _, f := range findings {
			if f.Component.Kind == kind {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, kind))
		}
	}
	return strings.Join(parts, ", ")
}
