// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	facts "github.com/alexremn/fleet-bom/catalog"
	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
)

func (c *cli) catalogCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "List and validate the rules",
		Args:  cobra.NoArgs, // without it a mistyped subcommand prints the help and exits 0
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(c.catalogListCommand(), c.catalogValidateCommand())
	return cmd
}

func (c *cli) catalogListCommand() *cobra.Command {
	var custom []string
	var output string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the built-in rules and those of --catalog",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			rules, err := loadRules(custom)
			if err != nil {
				return err
			}
			return render.Rules(c.stdout, output, rules, facts.AsOf)
		},
	}
	addCatalogFlag(cmd, &custom)
	cmd.Flags().StringVarP(&output, "output", "o", "human", "output `format`: human or json")
	return cmd
}

func (c *cli) catalogValidateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <path>...",
		Short: "Check rule files, or directories of rule files",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, paths []string) error {
			var errs []error
			for _, path := range paths {
				rules, err := catalog.Load([]string{path})
				if err != nil {
					errs = append(errs, err)
					continue
				}
				if _, err := fmt.Fprintf(c.stdout, "ok: %s (%s)\n", path, render.Plural(len(rules), "rule", "rules")); err != nil {
					return err
				}
			}
			if len(errs) == 0 {
				_, err := catalog.Load(paths) // an ID may be taken in another path
				return err
			}
			return errors.Join(errs...)
		},
	}
}

func addCatalogFlag(cmd *cobra.Command, paths *[]string) {
	// Not a comma-separated list: a path may contain a comma.
	cmd.Flags().StringArrayVar(paths, "catalog", nil,
		"rule `file or directory` to add; a rule replaces the built-in one with its ID (repeatable)")
}

// loadRules returns the built-in rules merged with the custom ones.
func loadRules(custom []string) ([]*model.Rule, error) {
	embedded, err := catalog.Embedded()
	if err != nil {
		return nil, err
	}
	extra, err := catalog.Load(custom)
	if err != nil {
		return nil, err
	}
	return catalog.Merge(embedded, extra), nil
}
