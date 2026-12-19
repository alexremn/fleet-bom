// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestPartialsOfAChartAreRead(t *testing.T) {
	in := files{
		"c/Chart.yaml":  "name: web\n",
		"c/values.yaml": "tag: 26.1.0\n",
		"c/templates/_pod.tpl": `{{/* The pod. */}}
{{- define "web.name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "web.pod" -}}
containers:
  - name: web
    image: "node:{{ .Values.tag }}"
  - name: sidecar
    image: php:8.2
    args:
      - --feature-gates=NodeSwap=true
{{- end }}
`,
		"c/templates/_job.yaml": "{{ define \"web.job\" }}\nimage: redis:7.2\n{{ end }}\n",
	}
	got := extract(t, in)
	got.expect(t, "c/templates/_pod.tpl", model.KindImage, want{`"node:`, "node 26.1.0"}, want{"php", "php 8.2"})
	got.expect(t, "c/templates/_pod.tpl", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
	got.expect(t, "c/templates/_job.yaml", model.KindImage, want{"redis", "redis 7.2"})
	got.expectWarnings(t)
}

func TestTemplateFileOutsideAChartIsNotRead(t *testing.T) {
	got := extract(t, files{"terraform/templates/user_data.tpl": "#!/bin/sh\n# apiVersion\nimage: node:26.1.0\nkubelet --feature-gates=A=true\n"})
	if len(got.components)+len(got.warnings) != 0 {
		t.Errorf("got %+v %+v", got.components, got.warnings)
	}
}

func TestPartialThatIsNotYAMLDoesNotMakeTheScanIncomplete(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml":           "name: web\n",
		"c/templates/_nginx.tpl": "server {\n  listen 80;\n  location / { return 200 \"ok\"; }\n}\n",
		"c/templates/_pod.tpl":   "{{ define \"a\" }}\na: b: c\nimage: redis:7.2\n{{ end }}\n",
	})
	got.expect(t, "c/templates/_pod.tpl", model.KindImage, want{"redis", "redis 7.2"})
	got.expectWarnings(t, "template-fallback c/templates/_pod.tpl:2")
}
