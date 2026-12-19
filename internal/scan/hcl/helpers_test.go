// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

// files is one repository: path to content.
type files map[string]string

func (f files) repo() *model.Repo {
	listed := slices.DeleteFunc(slices.Sorted(maps.Keys(f)), func(path string) bool {
		return model.Classify(path) == model.FileNone
	})
	return &model.Repo{
		Name:  "repo",
		Files: listed,
		Read: func(path string) ([]byte, error) {
			content, ok := f[path]
			if !ok {
				return nil, fs.ErrNotExist
			}
			return []byte(content), nil
		},
	}
}

func (f files) with(path, content string) files {
	f[path] = content
	return f
}

// show renders a component as "file:line kind name version", with "?" after
// the version when it is unknown.
func show(c model.Component) string {
	s := fmt.Sprintf("%s:%d %s %s %s", c.File, c.Line, c.Kind, c.Name, c.Version)
	if c.Kind != model.KindFeatureGate && !c.Spec.Known() {
		s += "?"
	}
	if c.Kind == model.KindFeatureGate {
		s += c.Raw
	}
	return s
}

// wantComponents checks the complete list of components, in order.
func wantComponents(t *testing.T, f files, want ...string) []model.Component {
	t.Helper()
	comps, warnings := hcl.Extract(f.repo())
	var got []string
	for _, c := range comps {
		got = append(got, show(c))
		checkInvariants(t, c)
	}
	if !slices.Equal(got, want) {
		t.Errorf("components:\n  %s\nwant:\n  %s\nwarnings: %v",
			strings.Join(got, "\n  "), strings.Join(want, "\n  "), warnings)
	}
	return comps
}

func checkInvariants(t *testing.T, c model.Component) {
	t.Helper()
	if len(c.Raw) > 200 || c.Raw == "" || strings.ContainsAny(c.Raw, model.Unknown+"\n") {
		t.Errorf("bad Raw %q in %+v", c.Raw, c)
	}
	for _, text := range []string{c.Version, c.Via, c.Name, c.Qualified, c.Spec.Reason()} {
		if strings.Contains(text, model.Unknown) {
			t.Errorf("placeholder in %+v", c)
		}
	}
	if c.Line < 1 || c.File == "" || c.Source == "" {
		t.Errorf("no location or source in %+v", c)
	}
}

// wantWarnings checks the complete list of warnings as "code file:line", and
// that each message contains the text after " ~ ".
func wantWarnings(t *testing.T, f files, want ...string) {
	t.Helper()
	_, warnings := hcl.Extract(f.repo())
	ok := len(warnings) == len(want)
	for i, w := range warnings {
		if strings.Contains(w.Message, model.Unknown) {
			t.Errorf("placeholder in %+v", w)
		}
		if ok {
			place, message, _ := strings.Cut(want[i], " ~ ")
			ok = place == fmt.Sprintf("%s %s:%d", w.Code, w.File, w.Line) && strings.Contains(w.Message, message)
		}
	}
	if !ok {
		t.Errorf("warnings %+v, want %q", warnings, want)
	}
}

func only(t *testing.T, f files) model.Component {
	t.Helper()
	comps, warnings := hcl.Extract(f.repo())
	if len(comps) != 1 {
		t.Fatalf("got %+v (warnings %+v), want one component", comps, warnings)
	}
	checkInvariants(t, comps[0])
	return comps[0]
}

const eksCluster = "resource \"aws_eks_cluster\" \"main\" {\n  version = %s\n}\n"

func cluster(expr string) string { return fmt.Sprintf(eksCluster, expr) }
