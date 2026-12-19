// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
)

const commandScan = "scan"

// scanFlags are the flags of scan.
type scanFlags struct {
	source                   sourceFlags
	catalogs, only           []string
	severity, failOn, output string
}

func (c *cli) scanCommand() *cobra.Command {
	var f scanFlags
	cmd := &cobra.Command{
		Use:   commandScan + " [paths...]",
		Short: "Report every place that a rule of the catalog selects",
		Long: `Scan directories (default: the current one) and report every place that a rule
of the catalog selects. A directory that holds clones is scanned as one
repository per clone.

Exit codes: 0 no finding at or above --fail-on, 2 at least one, 1 error or
incomplete scan.`,
		Example: `  fleet-bom scan ./repos
  fleet-bom scan --only NODE-26-JSON-PARSE,EKS-EOL-VERSIONS ./repos
  fleet-bom scan --severity high --fail-on critical -o sarif . > fleet-bom.sarif
  fleet-bom scan --org acme`,
		RunE: func(cmd *cobra.Command, paths []string) error {
			req, err := f.request(cmd, paths)
			if err != nil {
				return err
			}
			return c.report(cmd.Context(), req)
		},
	}
	addCatalogFlag(cmd, &f.catalogs)
	flags := cmd.Flags()
	flags.StringSliceVar(&f.only, "only", nil, "evaluate only these advisory `IDs` (comma-separated)")
	flags.StringVar(&f.severity, "severity", string(model.SeverityLow),
		"do not report findings below this `level`: low, medium, high or critical")
	flags.StringVar(&f.failOn, "fail-on", string(model.SeverityLow),
		"exit with 2 only for a reported finding at or above this `level`")
	f.source.add(cmd)
	addOutputFlag(cmd, &f.output)
	return cmd
}

// request checks the flags before anything is read.
func (f *scanFlags) request(cmd *cobra.Command, paths []string) (request, error) {
	req := request{command: commandScan, output: f.output}
	err := checkOutput(f.output)
	if err != nil {
		return req, err
	}
	if req.severity, err = model.ParseSeverity(f.severity); err != nil {
		return req, fmt.Errorf("--severity: %w", err)
	}
	if req.failOn, err = model.ParseSeverity(f.failOn); err != nil {
		return req, fmt.Errorf("--fail-on: %w", err)
	}
	if req.source, err = f.source.source(cmd, paths); err != nil {
		return req, err
	}
	if req.rules, err = loadRules(f.catalogs); err != nil {
		return req, err
	}
	if cmd.Flags().Changed("only") {
		if req.rules, err = catalog.Select(req.rules, f.only); err != nil {
			return req, fmt.Errorf("--only: %w", err)
		}
	}
	return req, nil
}
