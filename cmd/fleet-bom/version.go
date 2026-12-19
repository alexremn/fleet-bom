// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alexremn/fleet-bom/catalog"
)

func versionText() string {
	return fmt.Sprintf("fleet-bom %s\nbuilt-in rules as of %s\n", version, catalog.AsOf)
}

func (c *cli) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version and the date of the built-in rules",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			_, err := fmt.Fprint(c.stdout, versionText())
			return err
		},
	}
}
