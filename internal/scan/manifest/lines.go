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
			lines = append(lines, line{strings.Clone(content), number}) // a component must not hold the whole file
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
func nodeVersion(data []byte, add adder) error {
	lines, err := versionLines(data)
	if err != nil {
		return err
	}
	add(pinned("node", lines[0].text, lines[0].number))
	return nil
}

func pythonVersion(data []byte, add adder) error {
	lines, err := versionLines(data)
	for _, l := range lines {
		if !add(pinned("python", l.text, l.number)) {
			break
		}
	}
	return err
}

// toolVersions reads "<tool> <version> [<fallback version>...]" lines.
func toolVersions(data []byte, add adder) error {
	lines, err := meaningful(data)
	for _, l := range lines {
		words := strings.Fields(l.text)
		tool, versions := strings.TrimPrefix(words[0], "core:"), words[1:] // "core:" is mise's built-in backend
		if len(versions) == 0 {
			versions = []string{""}
		}
		for _, v := range versions {
			if !add(pinned(tool, v, l.number)) {
				return err
			}
		}
	}
	return err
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
