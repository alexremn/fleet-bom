// SPDX-License-Identifier: Apache-2.0

package manifest_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/manifest"
)

// The limit holds while a file is read: the fourth file is never opened.
func TestComponentsOfARepositoryAreLimited(t *testing.T) {
	for file, content := range map[string]string{
		".tool-versions":  "nodejs" + strings.Repeat(" 26", 80_000),
		".python-version": strings.Repeat("3.13\n", 80_000),
		"package.json":    `{"engines":[` + strings.Repeat(`"node 26",`, 79_999) + `"node 26"]}`,
		"composer.json":   `{"require":{"php":[` + strings.Repeat(`"8.2",`, 79_999) + `"8.2"]}}`,
		"pyproject.toml":  "[tool.poetry.dependencies]\npython = [" + strings.Repeat(`"3.13",`, 80_000) + "]\n",
	} {
		t.Run(file, func(t *testing.T) {
			read := ""
			r := &model.Repo{
				Files: []string{"a/" + file, "b/" + file, "c/" + file, "d/" + file},
				Read:  func(path string) ([]byte, error) { read = path; return []byte(content), nil },
			}

			components, warnings := manifest.Extract(r)

			if len(components) != model.MaxComponents || read != "c/"+file {
				t.Errorf("%d components, read up to %s", len(components), read)
			}
			if len(warnings) != 1 || warnings[0].Code != model.WarnTooLarge || warnings[0].File != "c/"+file ||
				!strings.Contains(warnings[0].Message, "more than 200000 components or notes; the rest of the runtime manifests") {
				t.Errorf("warnings %+v", warnings)
			}
		})
	}
}
