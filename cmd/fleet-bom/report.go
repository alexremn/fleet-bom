// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alexremn/fleet-bom/internal/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
)

func addOutputFlag(cmd *cobra.Command, output *string) {
	cmd.Flags().StringVarP(output, "output", "o", "human", "output `format`: "+strings.Join(render.Formats, ", "))
}

// checkOutput refuses a format before the scan, not after it.
func checkOutput(format string) error {
	if !slices.Contains(render.Formats, format) {
		return fmt.Errorf("--output: unknown format %q; use one of: %s", format, strings.Join(render.Formats, ", "))
	}
	return nil
}

// request is what scan and query have in common.
type request struct {
	command  string
	query    string
	rules    []*model.Rule
	source   source
	output   string
	severity model.Severity // findings below it are not reported; "" reports all
	failOn   model.Severity // reported findings from here on give exit code 2; "" is any
}

// report scans, prints the report, the warnings and the notes, and sets the
// exit code.
func (c *cli) report(ctx context.Context, req request) error {
	inv, err := c.collect(ctx, req.source)
	if err != nil {
		return err
	}
	r := model.Report{
		ToolVersion: version, Command: req.command, Query: req.query, Rules: req.rules,
		Repos: slices.Sorted(slices.Values(inv.repos)), Files: inv.files, Components: len(inv.components),
		Findings: atLeast(catalog.Match(req.rules, inv.components), req.severity), Warnings: inv.warnings,
	}
	if r.Files == 0 && r.Complete() {
		return fmt.Errorf("nothing to scan in %s: no Dockerfile, YAML, Terraform, workflow or runtime manifest found "+
			"(ignored files do not count)", req.source)
	}
	if err := render.Render(c.stdout, req.output, r, render.Options{Color: c.hasColor()}); err != nil {
		return err
	}
	incomplete := c.printWarnings(r.Warnings)
	if req.command == commandQuery && len(r.Findings) == 0 {
		c.explainNoMatch(req.rules[0], inv.components)
	}
	switch {
	case len(atLeast(r.Findings, req.failOn)) > 0:
		c.code = exitFindings
	case incomplete > 0:
		return fmt.Errorf("scan incomplete: %s; fix or list the paths in .fleet-bom-ignore",
			render.Plural(incomplete, "warning", "warnings"))
	}
	return nil
}

func atLeast(findings []model.Finding, severity model.Severity) []model.Finding {
	var kept []model.Finding
	for _, f := range findings {
		if f.Severity.Rank() >= severity.Rank() {
			kept = append(kept, f)
		}
	}
	return kept
}

// hasColor reports whether stdout is a terminal that may be coloured.
func (c *cli) hasColor() bool {
	file, ok := c.stdout.(*os.File)
	if !ok || c.getenv("NO_COLOR") != "" {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// printWarnings prints each warning that makes the scan incomplete, one line
// for all notes, and returns the number of the former.
func (c *cli) printWarnings(warnings []model.Warning) int {
	incomplete := 0
	notes := map[string]int{}
	for _, w := range warnings {
		if !w.Incomplete() {
			notes[w.Code]++
			continue
		}
		incomplete++
		place := w.Repo
		if w.File != "" {
			place += ":" + w.File
		}
		if w.Line > 0 {
			place += fmt.Sprintf(":%d", w.Line)
		}
		c.logf("warning: %s: %s [%s]", place, w.Message, w.Code)
	}
	var parts []string
	for _, note := range []struct{ code, one, many string }{
		{model.NoteUnresolved, "reference could not be resolved statically", "references could not be resolved statically"},
		{model.NoteFallback, "templated document was read line by line", "templated documents were read line by line"},
		{model.NoteNested, "directory looks like a repository of its own", "directories look like repositories of their own"},
		{model.NoteEmpty, "argument holds no supported file", "arguments hold no supported file"},
		{model.NoteSymlink, "symbolic link was not followed", "symbolic links were not followed"},
	} {
		if n := notes[note.code]; n > 0 {
			parts = append(parts, render.Plural(n, note.one, note.many))
		}
	}
	if len(parts) > 0 {
		c.logf("note: %s (see -o json)", strings.Join(parts, ", "))
	}
	return incomplete
}
