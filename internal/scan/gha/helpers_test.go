// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/gha"
)

const (
	workflowFile = ".github/workflows/ci.yml"
	actionFile   = ".github/actions/setup/action.yml"

	checkoutSHA = "11bd71901bbe5b1630ceea73d27597364c9af683"
)

func repoOf(files map[string]string) *model.Repo {
	return &model.Repo{
		Files: slices.Sorted(maps.Keys(files)),
		Read: func(path string) ([]byte, error) {
			content, found := files[path]
			if !found {
				return nil, fs.ErrNotExist
			}
			return []byte(content), nil
		},
	}
}

// extract runs the extractor on one file and checks what holds for every
// component, whatever the test is about.
func extract(t *testing.T, file, content string) ([]model.Component, []model.Warning) {
	t.Helper()
	components, warnings := gha.Extract(repoOf(map[string]string{file: content}))
	last := strings.Count(content, "\n") + 1
	for _, c := range components {
		if c.File != file || c.Source != model.SourceActions || c.Line < 1 || c.Line > last {
			t.Errorf("wrong location: %s:%d, source %q", c.File, c.Line, c.Source)
		}
		if len(c.Raw) > 200 || strings.Contains(c.Raw+c.Version+c.Via+c.Spec.Reason(), model.Unknown) {
			t.Errorf("raw text is too long or holds the placeholder: %q", c.Raw)
		}
	}
	return components, warnings
}

// show prints a component as "line kind name@version", followed by the
// reason of an unknown version and by the origin of the value.
func show(c model.Component) string {
	text := fmt.Sprintf("%d %s %s@%s", c.Line, c.Kind, c.Name, c.Version)
	if !c.Spec.Known() {
		text += " ?" + c.Spec.Reason()
	}
	if c.Via != "" {
		text += " via " + c.Via
	}
	return text
}

// expect extracts a file that must give no warning and compares the result
// with the given lines, in order of appearance.
func expect(t *testing.T, file, content string, want ...string) {
	t.Helper()
	components, warnings := extract(t, file, content)
	for _, w := range warnings {
		t.Errorf("unexpected warning: %+v", w)
	}
	compare(t, components, want)
}

func compare(t *testing.T, components []model.Component, want []string) {
	t.Helper()
	var got []string
	for _, c := range components {
		got = append(got, show(c))
	}
	if !slices.Equal(got, want) {
		t.Errorf("components\n got: %s\nwant: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

// expectWarning extracts a file that must give exactly one warning.
func expectWarning(t *testing.T, file, content, code string, line int, message string, want ...string) {
	t.Helper()
	components, warnings := extract(t, file, content)
	compare(t, components, want)
	if len(warnings) != 1 {
		t.Fatalf("got %d warnings, want 1: %+v", len(warnings), warnings)
	}
	w := warnings[0]
	if w.Code != code || w.File != file || w.Line != line || !strings.Contains(w.Message, message) {
		t.Errorf("got %+v, want %s in line %d with %q", w, code, line, message)
	}
}

// steps wraps steps in a workflow; the first one is on line 4.
func steps(text string) string {
	return "jobs:\n  build:\n    steps:\n" + text
}
