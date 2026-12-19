// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"slices"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

var poetryPython = []string{"tool", "poetry", "dependencies", "python"}

// pyproject reads project.requires-python and Poetry's python dependency,
// which is a constraint, a table with a version, or an array of either.
func pyproject(data []byte) ([]model.Component, error) {
	var comps []model.Component
	poetryLine, hasVersion := 0, false
	err := walkTOML(data, func(path []string, text string, line int) {
		switch {
		case under(path, "project", "requires-python"):
			comps = append(comps, semver("python", text, line))
		case under(path, "project", "dynamic") && text == "requires-python":
			comps = append(comps, runtime("python", "", version.Unknown("requires-python is dynamic"), line))
		case under(path, poetryPython...):
			if !slices.ContainsFunc(path[len(poetryPython):], isAttribute) {
				comps = append(comps, semver("python", text, line))
				hasVersion = true
			} else if poetryLine == 0 {
				poetryLine = line
			}
		}
	})
	if poetryLine > 0 && !hasVersion {
		comps = append(comps, semver("python", "", poetryLine))
	}
	return comps, err
}

// isAttribute reports whether a key of Poetry's dependency table holds
// something else than the version: markers, extras, optional.
func isAttribute(key string) bool { return key != "[]" && key != "version" }
