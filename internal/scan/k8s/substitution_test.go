// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// inBothSpellings gives a file with $NAME and the same with ${NAME}.
func inBothSpellings(t *testing.T, content string) (bare, braced string) {
	t.Helper()
	return strings.NewReplacer("<", "$", ">", "").Replace(content), strings.NewReplacer("<", "${", ">", "}").Replace(content)
}

func TestVariableWithoutBracesIsReadLikeOneWithBraces(t *testing.T) {
	const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for name, c := range map[string]struct{ file, content, image, note string }{
		"registry":                 {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: <REGISTRY>/node:26.1.0\n", "node 26.1.0", ""},
		"registry and path":        {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: '<REGISTRY>/acme/node:26.1.0'\n", "node 26.1.0", ""},
		"registry with a port":     {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: <HOST>:5000/node:26.1.0\n", "node 26.1.0", ""},
		"proxy of GitLab CI":       {".gitlab-ci.yml", "test:\n  image: <CI_DEPENDENCY_PROXY_GROUP_IMAGE_PREFIX>/node:26.1.0\n", "node 26.1.0", ""},
		"Compose":                  {"compose.yaml", "services:\n  web:\n    image: <REGISTRY>/node:26.1.0\n", "node 26.1.0", ""},
		"registry key of values":   {"values.yaml", "image:\n  registry: <REGISTRY>\n  repository: acme/node\n  tag: 26.1.0\n", "node 26.1.0", ""},
		"repository key of values": {"values.yaml", "image:\n  repository: <REGISTRY>/node\n  tag: 26.1.0\n", "node 26.1.0", ""},
		"key that ends in image":   {"values.yaml", "sidecarImage: <REGISTRY>/node:26.1.0\n", "node 26.1.0", ""},
		"tag":                      {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: node:<TAG>\n", "node ?", ""},
		"part of a tag":            {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: node:26-<VARIANT>\n", "node ?", ""},
		"tag key":                  {"values.yaml", "image: {repository: node, tag: '<TAG>'}\n", "node ?", ""},
		"tag and digest":           {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: node:<TAG>" + digest + "\n", "node ?", ""},
		"everything":               {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: <IMAGE>\n", "", "image name is not static: <IMAGE>"},
		"name and tag":             {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: <IMAGE>:<TAG>\n", "", "image name is not static: <IMAGE>:<TAG>"},
		"part of the name":         {"a.yaml", "apiVersion: v1\nkind: Pod\nimage: acme/web-<ENV>:1.0\n", "", "image name is not static: acme/web-<ENV>:1.0"},
		"picture":                  {"a.yaml", "a: {image: '<NAME>.svg'}\n", "", ""},
		"address":                  {"a.yaml", "a: {image: 'https://<HOST>/node:26.1.0'}\n", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			bare, braced := inBothSpellings(t, c.content)
			bareNote, bracedNote := inBothSpellings(t, c.note)
			for content, note := range map[string]string{bare: bareNote, braced: bracedNote} {
				got := extract(t, files{c.file: content})
				var images, notes []string
				for _, found := range got.components {
					if found.Kind == model.KindImage {
						images = append(images, describe(found))
					}
				}
				for _, w := range got.warnings {
					notes = append(notes, w.Message)
				}
				if strings.Join(images, ", ") != c.image || strings.Join(notes, ", ") != note {
					t.Errorf("%s\ngot %q and notes %q", content, images, notes)
				}
			}
		})
	}
}

func TestVersionThatIsAVariableWithoutBracesIsUnknown(t *testing.T) {
	got := extract(t, files{
		"cluster.yaml": "apiVersion: eksctl.io/v1alpha5\nkind: ClusterConfig\nmetadata: {name: prod, version: $K8S_VERSION}\n",
		"flux.yaml":    "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nspec: {chart: {spec: {chart: nginx, version: $NGINX}}}\n",
		"chart.yaml":   "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nspec: {chart: {spec: {chart: $CHART, version: 1.0.0}}}\n",
	})
	for _, c := range got.components {
		if c.Kind != model.KindAPI && (c.Spec.Known() || strings.Contains(c.Version+c.Name, "$")) {
			t.Errorf("got %+v", c)
		}
	}
	got.expect(t, "flux.yaml", model.KindChart, want{"nginx", "nginx ?"})
	got.expect(t, "chart.yaml", model.KindChart)
	got.expectWarnings(t, "unresolved chart.yaml:3 chart name is not static: $CHART")
}

func TestDollarThatIsNoVariableStaysANote(t *testing.T) {
	got := extract(t, files{"compose.yaml": `services:
  escaped: {image: $$REGISTRY/node:26.1.0}
  number: {image: $1/node:26.1.0}
  command: {image: $(REGISTRY)/php:8.2}
`})
	got.expect(t, "compose.yaml", model.KindImage, want{"php", "php 8.2"})
	got.expectWarnings(t,
		"unresolved compose.yaml:2 image name is not static: $$REGISTRY/node:26.1.0",
		"unresolved compose.yaml:3 image name is not static: $1/node:26.1.0")
}

// What is printed must not depend on the spelling, credentials least of all.
func TestReportIsTheSameForBothSpellingsOfAVariable(t *testing.T) {
	for _, line := range []string{
		"image: <REGISTRY>/node:26.1.0", "image: <REGISTRY>/<IMAGE>?token=canary", "image: <REGISTRY>/node?token=canary",
		"image: canary@<REGISTRY>/node:26.1.0", "image: canary:canary@<REGISTRY>/<IMAGE>", "image: canary:<PASSWORD>@registry/node:26.1.0",
		"image: 'docker://canary@<REGISTRY>/node:26.1.0'", "image: 'https://canary:<PASSWORD>@host/node'",
		"image: {repository: node, registry: 'canary@<REGISTRY>', tag: '<TAG>'}", "image: {repository: '<REGISTRY>/node', digest: '<DIGEST>'}",
		"images: [{name: web, newName: 'canary@<REGISTRY>/node', newTag: '<TAG>'}]", "kustomize: {images: ['web=canary@<REGISTRY>/node:<TAG>']}",
		"repository: <REGISTRY>/node", "repository: acme/<NAME>", "webImage: <IMAGE>", "webImage: <IMAGE>:1.0",
	} {
		var reports []string
		bare, braced := inBothSpellings(t, line)
		for _, content := range []string{bare, braced} {
			got := extract(t, files{"a.yaml": content + "\n"})
			report := fmt.Sprintf("%+v\n", got.warnings)
			for _, c := range got.components {
				report += describe(c) + " " + c.Spec.Reason()
				c.Spec = version.Spec{} // prints pointers
				report += fmt.Sprintf(" %+v\n", c)
			}
			reports = append(reports, strings.ReplaceAll(report, "}", ""))
		}
		if reports[0] != strings.ReplaceAll(reports[1], "${", "$") || strings.Contains(reports[0], "canary") {
			t.Errorf("%s:\n%s\n%s", line, reports[0], reports[1])
		}
	}
}
