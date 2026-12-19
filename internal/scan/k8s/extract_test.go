// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/k8s"
)

type files map[string]string

// result is what Extract returned for a set of files, sorted as scan.Run does.
type result struct {
	files      files
	components []model.Component
	warnings   []model.Warning
}

func extract(t *testing.T, in files) result {
	t.Helper()
	components, warnings := k8s.Extract(&model.Repo{
		Files: slices.Sorted(maps.Keys(in)),
		Read: func(path string) ([]byte, error) {
			content, ok := in[path]
			if !ok {
				return nil, fs.ErrNotExist
			}
			return []byte(content), nil
		},
	})
	for _, c := range components {
		if strings.Contains(c.Raw+c.Name+c.Version+c.Via+c.Qualified, model.Unknown) {
			t.Errorf("placeholder left in %+v", c)
		}
		if len(c.Raw) > 200 || c.Line < 1 || c.Source == "" || c.Repo != "" {
			t.Errorf("malformed component %+v", c)
		}
	}
	for _, w := range warnings {
		if strings.Contains(w.Message, model.Unknown) || w.File == "" {
			t.Errorf("malformed warning %+v", w)
		}
	}
	return result{in, model.SortComponents(components), model.SortWarnings(warnings)}
}

// want is one expected entry: the only line of the file that contains at, and
// "name version" (gates: "Name=value", a version that is not known: "?").
type want struct{ at, is string }

func lineOf(t *testing.T, source, text string) int {
	t.Helper()
	if strings.Count(source, text) != 1 {
		t.Fatalf("%q must occur exactly once in the fixture", text)
	}
	before, _, _ := strings.Cut(source, text)
	return 1 + strings.Count(before, "\n")
}

func describe(c model.Component) string {
	switch {
	case c.Kind == model.KindFeatureGate:
		return c.Raw
	case c.Kind == model.KindAPI:
		return c.Name
	case !c.Spec.Known():
		return strings.TrimSpace(c.Name+" "+c.Version) + " ?"
	}
	return c.Name + " " + c.Version
}

// expect compares every component of one kind in one file.
func (r result) expect(t *testing.T, file string, kind model.Kind, wants ...want) {
	t.Helper()
	var got, expected []string
	for _, c := range r.components {
		if c.File == file && c.Kind == kind {
			got = append(got, fmt.Sprintf("%d: %s", c.Line, describe(c)))
		}
	}
	for _, w := range wants {
		expected = append(expected, fmt.Sprintf("%d: %s", lineOf(t, r.files[file], w.at), w.is))
	}
	slices.Sort(got)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		t.Errorf("%s in %s:\n got %s\nwant %s", kind, file, strings.Join(got, " | "), strings.Join(expected, " | "))
	}
}

// expectWarnings compares all warnings: "code file:line message", where the
// message may be cut.
func (r result) expectWarnings(t *testing.T, wants ...string) {
	t.Helper()
	ok := len(r.warnings) == len(wants)
	var got []string
	for i, w := range r.warnings {
		text := fmt.Sprintf("%s %s:%d %s", w.Code, w.File, w.Line, w.Message)
		got = append(got, text)
		ok = ok && strings.HasPrefix(text, wants[i])
	}
	if !ok {
		t.Errorf("warnings:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(wants, "\n     "))
	}
}

func (r result) only(t *testing.T, kind model.Kind) model.Component {
	t.Helper()
	var found []model.Component
	for _, c := range r.components {
		if c.Kind == kind {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want exactly one %s, got %+v", kind, found)
	}
	return found[0]
}

func TestUnreadableFileIsReportedAndTheOthersAreRead(t *testing.T) {
	components, warnings := k8s.Extract(&model.Repo{
		Files: []string{"a.yaml", "b.yaml"},
		Read: func(path string) ([]byte, error) {
			if path == "a.yaml" {
				return nil, model.ErrTooLarge
			}
			return []byte("apiVersion: v1\nkind: Pod\n"), nil
		},
	})
	if len(components) != 1 || len(warnings) != 1 || warnings[0].Code != model.WarnTooLarge || warnings[0].File != "a.yaml" {
		t.Errorf("got %+v %+v", components, warnings)
	}
}

func TestSourceTellsHelmFromKubernetes(t *testing.T) {
	const pod = "apiVersion: v1\nkind: Pod\n"
	got := extract(t, files{
		"k8s/pod.yaml":             pod,
		"chart/Chart.yaml":         "name: web\nversion: 1.0.0\n",
		"chart/values.yaml":        "image: node:26.1.0\n",
		"chart/templates/pod.yaml": pod,
	})
	for _, c := range got.components {
		want := model.SourceHelm
		if c.File == "k8s/pod.yaml" {
			want = model.SourceKubernetes
		}
		if c.Source != want {
			t.Errorf("%s: source %s, want %s", c.File, c.Source, want)
		}
	}
	if len(got.components) != 4 {
		t.Errorf("got %+v", got.components)
	}
}

func TestUTF16ManifestIsRead(t *testing.T) {
	// "kubectl get -o yaml > pod.yaml" in Windows PowerShell writes this.
	const manifest = "apiVersion: v1\r\nkind: Pod\r\nspec:\r\n  containers:\r\n  - image: node:26.1.0\r\n"
	encoded := "\xff\xfe"
	for _, b := range []byte(manifest) {
		encoded += string([]byte{b, 0})
	}
	c := extract(t, files{"pod.yaml": encoded}).only(t, model.KindImage)
	if c.Name != "node" || c.Version != "26.1.0" || c.Line != 5 {
		t.Errorf("got %+v", c)
	}
}
