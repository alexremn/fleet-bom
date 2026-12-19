// SPDX-License-Identifier: Apache-2.0

package gates_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/gates"
)

type gate = gates.Gate

func check(t *testing.T, got []gate, want ...gate) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseList(t *testing.T) {
	for _, tc := range []struct {
		list string
		want []gate
	}{
		{"A=true,B=false", []gate{{"A", "true", 0}, {"B", "false", 0}}},
		{" A = TRUE , B=False ", []gate{{"A", "true", 0}, {"B", "false", 0}}},
		{"A=${x},B=1,C=", []gate{{"A", "", 0}, {"B", "", 0}, {"C", "", 0}}},
		{"A=\uFFFD", []gate{{"A", "", 0}}},
		{`"A=true,B=false"`, []gate{{"A", "true", 0}, {"B", "false", 0}}},
		{"A=true --v=2", []gate{{"A", "true", 0}}},
		{"A=true=x", []gate{{"A", "", 0}}},
		{"A-B=true,1A=true,=true,\uFFFD=true,$X=true,Ok9=true", []gate{{"Ok9", "true", 0}}},
		{"", nil}, {",,", nil}, {"words only", nil},
	} {
		t.Run(tc.list, func(t *testing.T) { check(t, gates.ParseList(tc.list), tc.want...) })
	}
}

func TestFromArgs(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []gate
	}{
		{"one item", []string{"kubelet", "--feature-gates=A=true,B=false"}, []gate{{"A", "true", 1}, {"B", "false", 1}}},
		{"single dash", []string{"-feature-gates=A=true"}, []gate{{"A", "true", 0}}},
		{"k3s style", []string{"feature-gates=A=true"}, []gate{{"A", "true", 0}}},
		{"underscore", []string{"--feature_gates=A=true", "feature_gates=B=true"}, []gate{{"A", "true", 0}, {"B", "true", 1}}},
		{"underscore, two items", []string{"--feature_gates", "A=true"}, []gate{{"A", "true", 1}}},
		{"underscore in shell text", []string{"-c", "kubelet --feature_gates=A=true"}, []gate{{"A", "true", 1}}},
		{"two items", []string{"--feature-gates", "A=true,B=false", "--v=2"}, []gate{{"A", "true", 1}, {"B", "false", 1}}},
		{"two items, single dash", []string{"-feature-gates", "A=true"}, []gate{{"A", "true", 1}}},
		{"flag without a list", []string{"--feature-gates", "--feature-gates=A=true"}, []gate{{"A", "true", 1}}},
		{"flag at the end", []string{"--feature-gates"}, nil},
		{"shell text", []string{"-c", "exec kubelet --v=2 --feature-gates=A=true"}, []gate{{"A", "true", 1}}},
		{"shell text over several lines", []string{"-c", "x\nkubelet \\\n --feature-gates A=true"}, []gate{{"A", "true", 1}}},
		{"list with spaces", []string{"--feature-gates=A=true, B=true"}, []gate{{"A", "true", 0}, {"B", "true", 0}}},
		{"two flags in one item", []string{"--feature-gates=A=true --x --feature-gates=B=true"}, []gate{{"A", "true", 0}, {"B", "true", 0}}},
		{"flag inside another flag's value", []string{"--kubelet-extra-args=--feature-gates=A=true"}, []gate{{"A", "true", 0}}},
		{"other flags", []string{"--v=2", "A=true", "--my-feature-gates=A=true", "--feature-gates-x=A=true"}, nil},
		{"nothing", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, gates.FromArgs(tc.args), tc.want...) })
	}
}

func TestFromTextReadsShellCommands(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []gate
	}{
		{"plain", "kube-apiserver --feature-gates=A=true,B=false", []gate{{"A", "true", 0}, {"B", "false", 0}}},
		{"underscore", "kubelet \\\n  --feature_gates=A=true", []gate{{"A", "true", 1}}},
		{"underscore in quotes", "x --kubelet-extra-args '--v=2 --feature_gates=A=true'", []gate{{"A", "true", 0}}},
		{"two words", "kubelet --feature-gates \\\n  A=true", []gate{{"A", "true", 1}}},
		{"continuation lines", "#!/bin/sh\nkubelet \\\n  --v=2 \\\n  --feature-gates=A=true", []gate{{"A", "true", 3}}},
		{"quoted argument", "/etc/eks/bootstrap.sh x \\\n  --kubelet-extra-args '--node-labels=a=b --feature-gates=A=true,B=false'",
			[]gate{{"A", "true", 1}, {"B", "false", 1}}},
		{"quoted argument without spaces", "bootstrap.sh --kubelet-extra-args '--feature-gates=A=true'", []gate{{"A", "true", 0}}},
		{"quoted twice", `sh -c "bootstrap.sh --kubelet-extra-args '--v=2 --feature-gates=A=true'"`, []gate{{"A", "true", 0}}},
		{"line inside a quoted script", "sh -c 'set -e\n\nkubelet --feature-gates=A=true'", []gate{{"A", "true", 2}}},
		{"continuation inside a quoted script", "sh -c \"kubelet \\\n --v=2 \\\n --feature-gates=A=true\"", []gate{{"A", "true", 2}}},
		{"environment file", `KUBELET_EXTRA_ARGS="--feature-gates=A=true"`, []gate{{"A", "true", 0}}},
		{"environment file, several flags", `KUBELET_EXTRA_ARGS="--v=2 --feature-gates=A=true"`, []gate{{"A", "true", 0}}},
		{"unbalanced apostrophe before it", "echo don't\nkubelet --feature-gates=A=true", []gate{{"A", "true", 1}}},
		{"comment", "# --feature-gates=A=true", nil},
		{"prose", "Use the --feature-gates flag to turn it on", nil},
		{"nothing", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, gates.FromText(tc.text), tc.want...) })
	}
}

func TestFromTextReadsEmbeddedConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []gate
	}{
		{"block", "kind: KubeletConfiguration\nfeatureGates:\n  A: true\n  B: false\nmaxPods: 10\nC: true",
			[]gate{{"A", "true", 2}, {"B", "false", 3}}},
		{"indented block", "  kubelet:\n    featureGates:\n      A: true\n    x: true", []gate{{"A", "true", 2}}},
		{"blank lines and comments", "featureGates: # why\n\n  A: true # x\n# C: true\n  B: \"false\"\n",
			[]gate{{"A", "true", 2}, {"B", "false", 4}}},
		{"crlf", "featureGates:\r\n  A: true\r\n", []gate{{"A", "true", 1}}},
		{"flow", "x: 1\nfeatureGates: {A: true, B: false}\n", []gate{{"A", "true", 1}, {"B", "false", 1}}},
		{"flow over several lines", "featureGates: {A: true,\n  B: false}\n", []gate{{"A", "true", 0}, {"B", "false", 1}}},
		{"value that is not a literal", "featureGates:\n  A: ${a}\n  B: {{ .b }}\n  C: true",
			[]gate{{"A", "", 1}, {"B", "", 2}, {"C", "true", 3}}},
		{"list item", "- featureGates:\n    A: true", []gate{{"A", "true", 1}}},
		{"JSON", "{\n  \"featureGates\": {\n    \"A\": true,\n    \"B\": false\n  },\n  \"C\": true\n}",
			[]gate{{"A", "true", 2}, {"B", "false", 3}}},
		{"JSON on one line", `{"kind":"KubeletConfiguration","featureGates":{"A":true}}`, []gate{{"A", "true", 0}}},
		{"string value", `featureGates: "A=true,B=false"`, []gate{{"A", "true", 0}, {"B", "false", 0}}},
		{"kubeadm extraArgs map", "extraArgs:\n  feature-gates: \"A=true\"", []gate{{"A", "true", 1}}},
		{"underscore", "extraArgs:\n  feature_gates: \"A=true\"\n- name: feature_gates\n  value: B=true", []gate{{"A", "true", 1}, {"B", "true", 3}}},
		{"kubeadm extraArgs list", "extraArgs:\n- name: feature-gates\n  value: \"A=true\"", []gate{{"A", "true", 2}}},
		{"two blocks", "featureGates:\n  A: true\n---\nfeatureGates:\n  B: true", []gate{{"A", "true", 1}, {"B", "true", 4}}},
		{"script and configuration", "cat <<EOF\nfeatureGates:\n  A: true\nEOF\nkubelet --feature-gates=B=true",
			[]gate{{"A", "true", 2}, {"B", "true", 4}}},
		{"another key", "myFeatureGates:\n  A: true\nfeatureGatesX:\n  B: true", nil},
		{"empty", "featureGates:\nA: true", nil},
		{"names only", "featureGates:\n  not-a-gate: true\n  - x", nil},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, gates.FromText(tc.text), tc.want...) })
	}
}

func TestHostileTextIsReadInReasonableTime(t *testing.T) {
	const n = 50_000
	nested := "--feature-gates=A=true x"
	for range 12 {
		nested = `"` + strings.ReplaceAll(strings.ReplaceAll(nested, `\`, `\\`), `"`, `\"`) + `"`
		if len(nested) > n {
			break
		}
	}
	for name, text := range map[string]string{
		"open braces": strings.Repeat("featureGates: {\n", n),
		"open quotes": strings.Repeat("' feature-gates ", n),
		"flags":       strings.Repeat("--feature-gates ", n),
		"deep quotes": nested,
	} {
		start := time.Now()
		got := gates.FromText(text)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s took %s", name, d)
		}
		if name == "deep quotes" && len(got) == 0 {
			t.Error("a gate below many quotes is lost")
		}
	}
}
