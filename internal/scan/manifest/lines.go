// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"bytes"
	"strings"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

type line struct {
	text   string
	number int // 1-based
}

// meaningful returns the lines that are left without comments and blanks.
func meaningful(data []byte) ([]line, error) {
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, &jsonpos.SyntaxError{Line: 1, Message: "not a UTF-8 text file"}
	}
	text := strings.ReplaceAll(strings.ToValidUTF8(string(data), "?"), model.Unknown, "?")
	var lines []line
	number := 0
	for raw := range strings.SplitSeq(text, "\n") {
		number++
		content, _, _ := strings.Cut(raw, "#")
		if content = strings.TrimSpace(content); content != "" {
			lines = append(lines, line{content, number})
		}
	}
	return lines, nil
}

// versionLines reads a file that exists to pin one runtime: without a version
// it still says that the runtime is used.
func versionLines(data []byte) ([]line, error) {
	lines, err := meaningful(data)
	if err == nil && len(lines) == 0 {
		lines = []line{{number: 1}}
	}
	return lines, err
}

// nodeVersion reads .nvmrc and .node-version, where only the first line counts.
func nodeVersion(data []byte) ([]model.Component, error) {
	lines, err := versionLines(data)
	if err != nil {
		return nil, err
	}
	return []model.Component{pinned("node", lines[0].text, lines[0].number)}, nil
}

func pythonVersion(data []byte) ([]model.Component, error) {
	lines, err := versionLines(data)
	var comps []model.Component
	for _, l := range lines {
		comps = append(comps, pinned("python", l.text, l.number))
	}
	return comps, err
}

// toolVersions reads "<tool> <version> [<fallback version>...]" lines.
func toolVersions(data []byte) ([]model.Component, error) {
	lines, err := meaningful(data)
	var comps []model.Component
	for _, l := range lines {
		words := strings.Fields(l.text)
		tool, versions := strings.TrimPrefix(words[0], "core:"), words[1:] // "core:" is mise's built-in backend
		if len(versions) == 0 {
			versions = []string{""}
		}
		for _, v := range versions {
			comps = append(comps, pinned(tool, v, l.number))
		}
	}
	return comps, err
}

// pinned reads a version or range as a version manager does: in "1.18.1-otp-27"
// the suffix names a build of 1.18.1, not a prerelease below it.
func pinned(name, ver string, line int) model.Component {
	c := semver(name, ver, line)
	if build := version.ParseTag(ver); c.Spec.Known() && build.Known() {
		c.Spec = build
	}
	return c
}
