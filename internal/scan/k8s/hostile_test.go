// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/model"
)

// The race detector on a busy machine takes several times as long as normal.
const patience = time.Minute

func TestHostileFilesAreReadInReasonableTime(t *testing.T) {
	const mb = 1 << 19
	repeat := func(s string, size int) string { return strings.Repeat(s, size/len(s)) }
	var manyKeys, lookUps, definitions strings.Builder
	for i := range 50_000 {
		fmt.Fprintf(&manyKeys, "k%d: v\n", i)
	}
	for i := range 2000 {
		fmt.Fprintf(&definitions, "{{define \"a%d\"}}x{{end}}", i)
		fmt.Fprintf(&lookUps, "a%d: {{ .Values.k%d }}\n", i, i)
	}
	big := "apiVersion: v1\nkind: Pod\na: &a |\n" + repeat("  featureGates: image: x\n", 4*mb)
	aliases := strings.Repeat("- *a\n", 4000)

	for name, in := range map[string]files{
		"many definitions and lines":      chartWith("", definitions.String()+strings.Repeat("\n", 4*mb)),
		"aliases of a large text":         {"a.yaml": big + "b:\n" + aliases},
		"aliases of a large image":        {"a.yaml": strings.Replace(big, "a: &a", "image: &a", 1) + "b:\n" + strings.Repeat("- {image: *a, repository: *a, tag: *a}\n", 4000)},
		"aliases of a large gate list":    {"a.yaml": big + "b:\n" + strings.Repeat("- {featureGates: *a}\n", 4000)},
		"look-ups in a large values file": chartWith(manyKeys.String(), lookUps.String()),
		"large value used often":          chartWith("a: "+strings.Repeat("x", mb)+"\n", strings.Repeat("a: {{ .Values.a | quote }}\n", 20_000)),
		"value used often":                chartWith("image: "+strings.Repeat("x", 1000)+"\na: "+strings.Repeat("1.", 500)+"\n", strings.Repeat("a: {{ .Values.image }} {{ .Values.a }}\n", 45_000)),
		"aliases of a large mapping":      {"a.yaml": "apiVersion: v1\nkind: List\na: &a\n  " + strings.ReplaceAll(manyKeys.String(), "\n", "\n  ") + "\nitems:\n" + repeat("- *a\n", mb/2)},
		"gate list of large mappings":     {"a.yaml": "a: &a\n  " + strings.ReplaceAll(manyKeys.String(), "\n", "\n  ") + "\nfeatureGates:\n" + repeat("- *a\n", mb/2)},
		"many small alias bombs":          {"a.yaml": "apiVersion: v1\n" + repeat(aliasBomb("---\n"), 2*mb)},
		"many images in one text":         {"a.yaml": "apiVersion: v1\na: |\n" + repeat("  image: a:1\n", 2*mb)},
		"many templated gates":            {"a.yaml": "apiVersion: v1\na: {{ x }}\nb: |\n" + repeat("  --feature-gates={{ .x }}\n", mb)},
		"many registries":                 {"a.yaml": "apiVersion: v1\n" + repeat("registry:\n", mb) + repeat("repository: a\n", mb) + "tag: 1\n"},
		"gates behind a long indentation": {"a.yaml": "a: |\n" + strings.Repeat(" ", mb) + "--feature-gates=" + manyGates() + "\n"},
		"gates on one broken line":        {"a.yaml": "x: [\nfeatureGates: {" + strings.ReplaceAll(manyGates(), "=true", ": true") + "}\n"},
		"short broken lines":              {"a.yaml": "image: }\n" + repeat("a\n", 4*mb)},
		"many patches":                    {"a.yaml": "patches:\n" + repeat("- patch: '[{op: add, path: /image, value: a}]'\n", mb)},
		"many operations":                 {"a.yaml": repeat("- {op: add, path: /a/image, value: a}\n", mb)},
		"operations with a long path":     {"a.yaml": "- {op: add, path: &a " + repeat("/a", mb) + ", value: &b [" + repeat("a,", mb) + "]}\n" + strings.Repeat("- {op: add, path: *a, value: *b}\n", 4000)},
		"many paths and values":           {"a.yaml": "- op: add\n" + repeat("  path: /image\n", mb) + repeat("  value: a\n", mb)},
		"aliases of a large patch":        {"a.yaml": "a: &a |\n" + repeat("  image: a:1\n", mb) + "patches:\n" + strings.Repeat("- *a\n- patch: *a\n", 40_000)},
		"many alias bombs in patches":     {"a.yaml": repeat("- patch: |\n    "+strings.ReplaceAll(aliasBomb(""), "\n", "\n    ")+"image: a\n", mb)},
		"patches in patches":              {"a.yaml": nestedPatches(800)},
		"patches on one line":             {"a.yaml": "patches: ['image: a:1', " + repeat(" ", mb) + repeat("'image: a:1', ", mb) + "]\n"},
		"patch full of escapes":           {"a.yaml": `patch: "[` + repeat(`\"\x61\n\", `, mb) + `{\"image\": \"a\"}]"` + "\n"},
		"actions after a long key":        chartWith("", strings.Repeat("a", 4000)+": "+strings.Repeat("{{- toYaml .x }}", 45_000)),
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			extract(t, in)
			if took := time.Since(start); took > patience {
				t.Errorf("took %s", took)
			} else {
				t.Logf("took %s", took)
			}
		})
	}
}

// nestedPatches is a patch in a patch, and so on, each on a line of its own.
func nestedPatches(depth int) string {
	var all strings.Builder
	for i := range depth {
		all.WriteString(strings.Repeat(" ", i) + "patch: |\n")
	}
	return all.String() + strings.Repeat(" ", depth) + "image: a:1\n"
}

// aliasBomb is a small document that stands for a million nodes.
func aliasBomb(header string) string {
	bomb := header + "a: &a {x: 1}\n"
	for c := 'b'; c <= 'g'; c++ {
		bomb += fmt.Sprintf("%c: &%c [%s]\n", c, c, strings.Repeat(fmt.Sprintf("*%c,", c-1), 10))
	}
	return bomb
}

func manyGates() string {
	var list strings.Builder
	for i := range 20_000 {
		fmt.Fprintf(&list, "Gate%d=true,", i)
	}
	return list.String()
}

func TestAliasBombDoesNotHideTheDocumentsBeforeIt(t *testing.T) {
	got := extract(t, files{"a.yaml": "apiVersion: v1\nkind: Pod\nimage: node:26.1.0\n" + aliasBomb("---\n") + aliasBomb("---\n")})
	got.expect(t, "a.yaml", model.KindImage, want{"node", "node 26.1.0"})
	got.expectWarnings(t, "parse-error a.yaml:4 document too large or too deeply aliased")
}

func TestComponentsAndNotesOfARepositoryAreLimited(t *testing.T) {
	const perFile = 80_000
	for name, line := range map[string]string{"components": "- image: a:1\n", "notes": "- image: ${A}\n"} {
		t.Run(name, func(t *testing.T) {
			in := files{}
			for _, file := range []string{"a.yaml", "b.yaml", "c.yaml", "d.yaml"} {
				in[file] = strings.Repeat(line, perFile)
			}
			got := extract(t, in)
			incomplete := 0
			for _, w := range got.warnings {
				if w.Incomplete() {
					incomplete++
					if w.Code != model.WarnTooLarge || w.File != "c.yaml" {
						t.Errorf("got %+v", w)
					}
				}
			}
			if incomplete != 1 || len(got.components) > model.MaxComponents || len(got.warnings) > model.MaxComponents+1 {
				t.Errorf("%d components, %d warnings, %d incomplete", len(got.components), len(got.warnings), incomplete)
			}
			if name == "components" && len(got.components) != model.MaxComponents {
				t.Errorf("%d components", len(got.components))
			}
		})
	}
}
