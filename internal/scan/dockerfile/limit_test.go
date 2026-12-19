// SPDX-License-Identifier: Apache-2.0

package dockerfile_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/dockerfile"
)

// The limit holds while a file is read: the fourth file is never opened.
func TestComponentsAndNotesOfARepositoryAreLimited(t *testing.T) {
	for name, content := range map[string]string{
		"images":            strings.Repeat("FROM a:1\n", 80_000),
		"unresolved images": strings.Repeat("FROM ${A}\n", 80_000),
		"unresolved lists":  "RUN apk add" + strings.Repeat(" \\\n$A", 80_000),
	} {
		t.Run(name, func(t *testing.T) {
			read := ""
			repo := &model.Repo{
				Files: []string{"a.Dockerfile", "b.Dockerfile", "c.Dockerfile", "d.Dockerfile"},
				Read:  func(path string) ([]byte, error) { read = path; return []byte(content), nil },
			}

			components, warnings := dockerfile.Extract(repo)

			last := warnings[len(warnings)-1]
			if last.Code != model.WarnTooLarge || last.File != "c.Dockerfile" || read != "c.Dockerfile" ||
				!strings.Contains(last.Message, "more than 200000 components or notes; the rest of the Dockerfiles") {
				t.Errorf("read up to %s, last warning %+v", read, last)
			}
			if len(components)+len(warnings) != model.MaxComponents+1 {
				t.Errorf("%d components, %d warnings", len(components), len(warnings))
			}
		})
	}
}

// The parser keeps a node of some hundred bytes for every word.
func TestADockerfileWithTooManyWordsIsNotParsed(t *testing.T) {
	for name, content := range map[string]string{
		"lines": strings.Repeat("X\n", 2_000_001), "words": "EXPOSE" + strings.Repeat(" \\\n1", 2_000_000),
	} {
		t.Run(name, func(t *testing.T) {
			components, warnings := extract(t, content)

			assertLines(t, "components", components, nil)
			assertLines(t, "warnings", warnings, []string{"0 file-too-large more than 2000000 words"})
		})
	}
}
