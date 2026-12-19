// SPDX-License-Identifier: Apache-2.0

package k8s_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	viaFlag     = "--feature-gates flag"
	viaMap      = "featureGates map"
	viaArgument = "feature-gates argument"
)

func (r result) expectVia(t *testing.T, want string) {
	t.Helper()
	for _, c := range r.components {
		if c.Kind == model.KindFeatureGate && c.Via != want {
			t.Errorf("%s: via %q, want %q", c.Raw, c.Via, want)
		}
	}
}

func TestGatesInAnArgumentAreReportedAtTheItem(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
spec:
  containers:
    - command:
        - kube-apiserver
        - --v=2
        - --feature-gates=NodeSwap=true,KubeletTracing=false
      args: ["--x", "--feature-gates=JobManagedBy=true"]
`})
	got.expect(t, "a.yaml", model.KindFeatureGate,
		want{"NodeSwap", "NodeSwap=true"}, want{"KubeletTracing", "KubeletTracing=false"}, want{"JobManagedBy", "JobManagedBy=true"})
	got.expectVia(t, viaFlag)
}

func TestGatesInTheItemAfterTheFlagAreReportedThere(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
command:
  - kube-controller-manager
  - --feature-gates
  - DisableCloudProviders=false,SeparateTaintEvictionController=true
`})
	got.expect(t, "a.yaml", model.KindFeatureGate,
		want{"Disable", "DisableCloudProviders=false"}, want{"Separate", "SeparateTaintEvictionController=true"})
}

func TestGatesInALiteralScriptHaveTheirOwnLine(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
command:
  - sh
  - -c
  - |
    set -e

    exec kubelet \
      --v=2 \
      --feature-gates=NodeSwap=true \
      --other
script: |
  #!/bin/sh
  kubelet --feature-gates KubeletTracing=true
folded: >
  one two
  kubelet --feature-gates=JobManagedBy=true
list:
  - --x
  - |
    --feature-gates=A=true,
    B=false
`})
	got.expect(t, "a.yaml", model.KindFeatureGate,
		want{"NodeSwap", "NodeSwap=true"}, want{"KubeletTracing", "KubeletTracing=true"}, want{"folded", "JobManagedBy=true"},
		want{"A=true", "A=true"}, want{"B=false", "B=false"})
}

func TestGateMapsAreReadAtAnyDepth(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: kubelet.config.k8s.io/v1beta1
kind: KubeletConfiguration
featureGates:
  InPlacePodVerticalScaling: true
  "RotateKubeletServerCertificate": "false"
nested:
  kubelet:
    featureGates: {NodeSwap: true}
grouped:
  featureGates:
    controller:
      JobManagedBy: true
  other: 1
`})
	got.expect(t, "a.yaml", model.KindFeatureGate,
		want{"InPlace", "InPlacePodVerticalScaling=true"}, want{"Rotate", "RotateKubeletServerCertificate=false"},
		want{"NodeSwap", "NodeSwap=true"}, want{"controller", "controller"}, want{"JobManagedBy", "JobManagedBy=true"})
	got.expectVia(t, viaMap)
}

func TestKubeadmExtraArgsInBothForms(t *testing.T) {
	got := extract(t, files{"cluster.yaml": `apiVersion: kubeadm.k8s.io/v1beta4
kind: ClusterConfiguration
apiServer:
  extraArgs:
    - name: authorization-mode
      value: Node,RBAC
    - name: feature-gates
      value: "CRDValidationRatcheting=true,A=false"
---
apiVersion: kubeadm.k8s.io/v1beta3
kind: ClusterConfiguration
controllerManager:
  extraArgs:
    feature-gates: "JobManagedBy=true"
scheduler:
  featureGates: "NodeSwap=true"
`})
	got.expect(t, "cluster.yaml", model.KindFeatureGate,
		want{"CRDValidation", "CRDValidationRatcheting=true"}, want{"A=false", "A=false"},
		want{"JobManagedBy", "JobManagedBy=true"}, want{"NodeSwap", "NodeSwap=true"})
	got.expectVia(t, viaArgument)
}

func TestGatesInAConfigEmbeddedInAString(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: ConfigMap
data:
  kubelet: |
    kind: KubeletConfiguration
    featureGates:
      NodeSwap: true
      KubeletTracing: false
`})
	got.expect(t, "a.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"}, want{"KubeletTracing", "KubeletTracing=false"})
	got.expectVia(t, viaMap)
}

func TestManifestWithOnlyGatesIsRead(t *testing.T) {
	got := extract(t, files{
		"k3s.yaml":   "kubelet-arg:\n  - feature-gates=NodeSwap=true\n",
		"talos.yaml": "cluster:\n  apiServer:\n    extraArgs:\n      feature-gates: JobManagedBy=true\n",
	})
	got.expect(t, "k3s.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"})
	got.expect(t, "talos.yaml", model.KindFeatureGate, want{"JobManagedBy", "JobManagedBy=true"})
}

func TestGateListThatIsNotStaticIsMentioned(t *testing.T) {
	got := extract(t, files{
		"c/Chart.yaml": "name: c\nversion: 1.0.0\n",
		"c/templates/a.yaml": `args:
  - --feature-gates=NodeSwap=true,{{ include "more" . }}
  - --feature-gates
  - {{ join "," .Values.gates }}
  - --other={{ include "x" . }}
one:
  feature-gates: {{ include "more" . | quote }}
two:
  featureGates:
    {{- toYaml .Values.gates | nindent 4 }}
three:
  featureGates:
    {{- range $k, $v := .Values.gates }}
    {{ $k }}: {{ $v }}
    {{- end }}
four: |
  kubelet --name={{ include "x" . }} --feature-gates=A=true \
    --feature-gates={{ include "x" . }}
`})
	got.expect(t, "c/templates/a.yaml", model.KindFeatureGate, want{"NodeSwap", "NodeSwap=true"}, want{"A=true", "A=true"})
	const message = " feature gate list is templated"
	got.expectWarnings(t,
		"unresolved c/templates/a.yaml:2"+message,
		"unresolved c/templates/a.yaml:4"+message,
		"unresolved c/templates/a.yaml:7"+message,
		"unresolved c/templates/a.yaml:10"+message,
		"unresolved c/templates/a.yaml:14"+message,
		"unresolved c/templates/a.yaml:18"+message)
}

func TestGatesWrittenAsAListAreRead(t *testing.T) {
	got := extract(t, files{"a.yaml": `apiVersion: v1
kind: Pod
featureGates:
  - NodeSwap
  - KubeletTracing=false
  - name: JobManagedBy
    enabled: true
`})
	got.expect(t, "a.yaml", model.KindFeatureGate,
		want{"NodeSwap", "NodeSwap"}, want{"KubeletTracing", "KubeletTracing=false"}, want{"JobManagedBy", "JobManagedBy=true"})
}

func TestGateFlagWithAnUnderscoreIsRead(t *testing.T) {
	got := extract(t, files{
		"args.yaml":   "args:\n  - --feature_gates=A=true\n  - --feature_gates\n  - B=true\n",
		"script.yaml": "run: |\n  set -e\n  kubelet --feature_gates=C=true\n",
		"map.yaml":    "extraArgs:\n  feature_gates: \"D=true\"\n",
		"list.yaml":   "extraArgs:\n  - name: feature_gates\n    value: \"E=true\"\n",
	})
	got.expect(t, "args.yaml", model.KindFeatureGate, want{"A=", "A=true"}, want{"B=", "B=true"})
	got.expect(t, "script.yaml", model.KindFeatureGate, want{"C=", "C=true"})
	got.expect(t, "map.yaml", model.KindFeatureGate, want{"D=", "D=true"})
	got.expect(t, "list.yaml", model.KindFeatureGate, want{"E=", "E=true"})
}
