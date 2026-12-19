// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alexremn/fleet-bom/internal/render"
)

// cli is one run of the program.
type cli struct {
	stdout, stderr io.Writer
	getenv         func(string) string
	code           int // the exit code when no command returns an error
}

func (c *cli) rootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "fleet-bom",
		Short: "Find where a runtime, platform version or feature gate is used across repositories",
		Long: `fleet-bom reads Dockerfiles, Kubernetes manifests, Helm charts, Terraform and
Terragrunt files, GitHub Actions workflows and runtime manifests, and reports
every place that uses what an advisory or a query selects, with its owner.

Exit codes: 0 no match, 2 matches, 1 error or incomplete scan.`,
		Version:       version,
		Args:          cobra.NoArgs,
		RunE:          func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate(versionText())
	root.SetOut(c.stdout)
	root.SetErr(c.stderr)
	root.AddCommand(c.scanCommand(), c.queryCommand(), c.catalogCommand(), c.versionCommand())
	return root
}

// printError prints every line of an error with the name of the program.
func (c *cli) printError(err error) {
	for line := range strings.Lines(err.Error()) {
		if line = strings.TrimSpace(line); line != "" {
			c.logf("fleet-bom: %s", line)
		}
	}
}

// logf writes one line to stderr.
func (c *cli) logf(format string, args ...any) {
	_, _ = fmt.Fprintln(c.stderr, render.Printable(fmt.Sprintf(format, args...)))
}
