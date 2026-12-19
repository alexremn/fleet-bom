// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/gha"
)

// manyFiles is a repository of n workflows with the same content. read counts
// the files that were opened.
func manyFiles(n int, content string, read *int) *model.Repo {
	repo := &model.Repo{Read: func(string) ([]byte, error) { *read++; return []byte(content), nil }}
	for i := range n {
		repo.Files = append(repo.Files, fmt.Sprintf(".github/workflows/%02d.yml", i))
	}
	return repo
}

func TestComponentsAndNotesOfARepositoryAreLimited(t *testing.T) {
	for name, step := range map[string]string{
		"actions":                 "      - uses: a/b@v1\n",
		"notes":                   "      - uses: ${{ x }}/b@v1\n",
		"more actions than steps": "      - uses: a/${{ matrix.x }}@v1\n",
	} {
		t.Run(name, func(t *testing.T) {
			read := 0
			content := "jobs:\n  b:\n    strategy: {matrix: {x: [a, b, c]}}\n    steps:\n" + strings.Repeat(step, 12_000)

			components, warnings := gha.Extract(manyFiles(20, content, &read))

			last := warnings[len(warnings)-1]
			if last.Code != model.WarnTooLarge ||
				!strings.Contains(last.Message, "more than 200000 components or notes; the rest of the workflows and actions") {
				t.Errorf("last warning %+v", last)
			}
			if len(components)+len(warnings) != model.MaxComponents+1 || read > 17 {
				t.Errorf("%d components, %d warnings, %d files read", len(components), len(warnings), read)
			}
		})
	}
}

// Every workflow stays in memory until the last one is read, because it can
// hold the inputs of another. So their total size is limited, too.
func TestTheWorkflowsOfARepositoryHaveALimitedSize(t *testing.T) {
	read := 0
	content := "env:\n" + strings.Repeat("  # a comment that makes the file large, as a license would\n", 80_000) + steps("      - uses: a/b@v1\n")

	components, warnings := gha.Extract(manyFiles(20, content, &read))

	if len(components) != 3 || read != 4 { // 4.8 MB each, 16 MiB together
		t.Errorf("%d components, %d files read", len(components), read)
	}
	if len(warnings) != 1 || warnings[0].Code != model.WarnTooLarge || warnings[0].File != ".github/workflows/03.yml" {
		t.Errorf("warnings %+v", warnings)
	}
}
