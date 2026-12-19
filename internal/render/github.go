// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// writeGithub writes workflow commands, which GitHub Actions turns into
// annotations.
func writeGithub(out *bytes.Buffer, r model.Report) {
	for _, f := range r.Findings {
		c := f.Component
		// The log shows the message only, so it repeats the location.
		writeCommand(out, githubCommand(f.Severity), c.File, c.Line, f.Rule.ID,
			location(c.Repo, c.File, c.Line)+": "+describe(f))
	}
	if incomplete := incompleteLine(r); incomplete != "" {
		writeCommand(out, "warning", "", 0, "", summaryLine(r)+"; "+incomplete)
	} else {
		writeCommand(out, "notice", "", 0, "", summaryLine(r))
	}
	warnings, _ := splitWarnings(r.Warnings)
	for _, w := range warnings {
		message := nonEmpty(location(w.Repo, w.File, w.Line), fmt.Sprintf("%s [%s]", w.Message, w.Code))
		writeCommand(out, "warning", w.File, w.Line, "", strings.Join(message, ": "))
	}
}

func githubCommand(severity model.Severity) string {
	if level := sarifLevel(severity); level != "note" {
		return level
	}
	return "notice"
}

func writeCommand(out *bytes.Buffer, command, file string, line int, title, message string) {
	var properties []string
	if file != "" {
		properties = append(properties, "file="+githubProperty(file))
	}
	if line > 0 {
		properties = append(properties, "line="+strconv.Itoa(line))
	}
	if title != "" {
		properties = append(properties, "title="+githubProperty(title))
	}
	if len(properties) > 0 {
		command += " " + strings.Join(properties, ",")
	}
	fmt.Fprintf(out, "::%s::%s\n", command, githubData(message))
}
