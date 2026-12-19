// SPDX-License-Identifier: Apache-2.0

package manifest_test

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/manifest"
	"github.com/alexremn/fleet-bom/internal/version"
)

// repo builds an in-memory repository.
func repo(files map[string]string) *model.Repo {
	return &model.Repo{
		Name:  "test",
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

// want is one expected component. The Spec is probed with versions it can (in)
// and cannot (out) resolve to; with no probes it must be unknown.
type want struct {
	name, version, via string
	line               int
	in, out            string
	reason             string // of an unknown Spec; "" skips the check
}

// extract runs the extractor on one file and expects no warning.
func extract(t *testing.T, file, content string) []model.Component {
	t.Helper()
	comps, warnings := manifest.Extract(repo(map[string]string{file: content}))
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", warnings)
	}
	return comps
}

func assertComponents(t *testing.T, file, content string, wants ...want) {
	t.Helper()
	comps := extract(t, file, content)
	if len(comps) != len(wants) {
		t.Fatalf("got %d components, want %d: %+v", len(comps), len(wants), comps)
	}
	for i, w := range wants {
		assertComponent(t, file, comps[i], w)
	}
}

func assertComponent(t *testing.T, file string, c model.Component, w want) {
	t.Helper()
	if c.Kind != model.KindRuntime || c.Source != model.SourceManifest || c.File != file {
		t.Errorf("wrong kind, source or file: %+v", c)
	}
	if c.Name != w.name || c.Version != w.version || c.Via != w.via || c.Line != w.line {
		t.Errorf("got %s %q via %q on line %d, want %s %q via %q on line %d",
			c.Name, c.Version, c.Via, c.Line, w.name, w.version, w.via, w.line)
	}
	if c.Spec.Known() != (w.in+w.out != "") {
		t.Errorf("%s %q: known is %t, reason %q", c.Name, c.Version, c.Spec.Known(), c.Spec.Reason())
		return
	}
	if w.reason != "" && c.Spec.Reason() != w.reason {
		t.Errorf("got reason %q, want %q", c.Spec.Reason(), w.reason)
	}
	for _, v := range strings.Fields(w.in) {
		if match(t, c.Spec, v) == version.NoMatch {
			t.Errorf("%s %q must be able to resolve to %s", c.Name, c.Version, v)
		}
	}
	for _, v := range strings.Fields(w.out) {
		if match(t, c.Spec, v) != version.NoMatch {
			t.Errorf("%s %q must not resolve to %s", c.Name, c.Version, v)
		}
	}
}

func match(t *testing.T, spec version.Spec, constraint string) version.Outcome {
	t.Helper()
	c, err := version.ParseConstraint(constraint)
	if err != nil {
		t.Fatal(err)
	}
	return version.Match(spec, c).Outcome
}

// assertParseError expects one incomplete-scan warning and no component.
func assertParseError(t *testing.T, file, content string, line int) {
	t.Helper()
	comps, warnings := manifest.Extract(repo(map[string]string{file: content}))
	if len(comps) != 0 {
		t.Errorf("unexpected components: %+v", comps)
	}
	if len(warnings) != 1 {
		t.Fatalf("got %d warnings, want 1: %+v", len(warnings), warnings)
	}
	w := warnings[0]
	if w.Code != model.WarnParse || w.File != file || w.Line != line || w.Message == "" {
		t.Errorf("got %+v, want a parse-error on line %d", w, line)
	}
}

func TestFilesOfOtherExtractorsAreLeftAlone(t *testing.T) {
	comps, warnings := manifest.Extract(repo(map[string]string{
		"Dockerfile": "FROM node:26", "values.yaml": "a: 1", "main.tf": "", "CODEOWNERS": "* @a",
	}))
	if len(comps)+len(warnings) != 0 {
		t.Errorf("got %+v %+v", comps, warnings)
	}
}

func TestManifestsInSubdirectoriesAreRead(t *testing.T) {
	assertComponents(t, "services/web/.nvmrc", "26.1.0\n", want{name: "node", version: "26.1.0", line: 1, in: "26.1.0", out: "26.1.1"})
}

func TestAFileThatCannotBeReadIsAWarningAndTheOthersAreStillScanned(t *testing.T) {
	r := repo(map[string]string{".python-version": "3.12.8"})
	r.Files = []string{".nvmrc", ".python-version", "go.mod"}
	read := r.Read
	r.Read = func(path string) ([]byte, error) {
		if path == "go.mod" {
			return nil, model.ErrTooLarge
		}
		return read(path)
	}

	comps, warnings := manifest.Extract(r)

	if len(comps) != 1 || comps[0].Name != "python" {
		t.Errorf("got components %+v", comps)
	}
	if len(warnings) != 2 || warnings[0].Code != model.WarnRead || warnings[0].File != ".nvmrc" ||
		warnings[1].Code != model.WarnTooLarge || warnings[1].File != "go.mod" {
		t.Errorf("got warnings %+v", warnings)
	}
}

func TestTheUnresolvedMarkerAndLongTextNeverReachOutput(t *testing.T) {
	long := strings.Repeat("9", 300)
	for file, content := range map[string]string{
		".nvmrc":         "26.\uFFFD.0" + long,
		".tool-versions": "no\uFFFDde\xff 26.\uFFFD\xfe" + long,
		"package.json":   `{"engines": {"node": "26.\uFFFD` + long + `"}}`,
		"pyproject.toml": "project.requires-python = \"3.\uFFFD" + long + "\"",
	} {
		t.Run(file, func(t *testing.T) {
			comps := extract(t, file, content)
			if len(comps) != 1 {
				t.Fatalf("got %+v", comps)
			}
			c := comps[0]
			if strings.Contains(c.Name+c.Version+c.Raw+c.Via, model.Unknown) || len(c.Raw) > 200 || c.Spec.Known() {
				t.Errorf("got %+v", c)
			}
			if strings.ToValidUTF8(c.Name+c.Version, "") != c.Name+c.Version {
				t.Errorf("invalid UTF-8 in %q %q", c.Name, c.Version)
			}
		})
	}
}
