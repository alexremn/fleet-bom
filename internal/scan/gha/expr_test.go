// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestMatrixValueIsReportedOnItsOwnLine(t *testing.T) {
	expect(t, workflowFile, `jobs:
  test:
    strategy:
      matrix:
        Python-Version:
          - 3.9
          - 3.10
        include:
          - python-version: "3.14"
            experimental: true
          - os: windows-latest
        exclude:
          - python-version: 3.9
    steps:
      - uses: ./setup
        with:
          python-version: ${{matrix.python-version}}
`,
		"7 runtime python@3.10 via matrix.python-version",
		"9 runtime python@3.14 via matrix.python-version")
}

func TestUnreadableMatrixPartsGiveAnUnknownVersion(t *testing.T) {
	const unknown = "runtime node@ ?not resolved statically: ${{ matrix.node }}"
	for name, tc := range map[string]struct {
		matrix string
		want   []string
	}{
		"no such key":          {"{os: [linux]}", []string{"7 " + unknown}},
		"matrix expression":    {"${{ fromJSON(needs.x.outputs.m) }}", []string{"7 " + unknown}},
		"empty list":           {"{node: []}", []string{"7 " + unknown}},
		"list expression":      {`{node: "${{ fromJSON(vars.N) }}"}`, []string{"3 runtime node@ ?not resolved statically: ${{ fromJSON(vars.N) }} via matrix.node"}},
		"nested object":        {"{node: [{v: 26}, 24]}", []string{"3 " + unknown + " via matrix.node", "3 runtime node@24 via matrix.node"}},
		"expression in a list": {`{node: [24, "${{ vars.N }}"]}`, []string{"3 runtime node@24 via matrix.node", "3 runtime node@ ?not resolved statically: ${{ vars.N }} via matrix.node"}},
		"include expression":   {`{node: [24], include: "${{ fromJSON(vars.I) }}"}`, []string{"3 runtime node@24 via matrix.node", "3 " + unknown + " via matrix.node"}},
		"include entry":        {`{node: [24], include: ["${{ fromJSON(vars.I) }}"]}`, []string{"3 runtime node@24 via matrix.node", "3 " + unknown + " via matrix.node"}},
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, workflowFile, "jobs:\n  a:\n    strategy: {matrix: "+strings.Replace(tc.matrix, "${{ fromJSON(needs.x.outputs.m) }}", `"${{ fromJSON(needs.x.outputs.m) }}"`, 1)+
				"}\n    steps:\n      - uses: ./setup\n        with:\n          node-version: ${{ matrix.node }}\n", tc.want...)
		})
	}
}

func TestNestedMatrixObjectsAreResolvedOnTheLineOfTheLiteral(t *testing.T) {
	expect(t, workflowFile, `jobs:
  a:
    strategy:
      matrix:
        cfg:
          - image: node:26.1.0
            tool: {node: {version: 26.2.0}}
          - name: no image here
        include:
          - cfg:
              Image: node:26.3.0
          - other: 1
    container: ${{ matrix.cfg.image }}
    steps:
      - uses: ./setup
        with:
          node-version: ${{ matrix.cfg.tool.node.version }}
`,
		"6 image node@26.1.0 via matrix.cfg.image",
		"11 image node@26.3.0 via matrix.cfg.image",
		"7 runtime node@26.2.0 via matrix.cfg.tool.node.version")
}

func TestNestedMatrixEntryThatIsNotAnObjectIsUnknown(t *testing.T) {
	expect(t, workflowFile, `jobs:
  a:
    strategy:
      matrix:
        cfg:
          - ${{ fromJSON(vars.CFG) }}
          - node: 24.1.0
    steps:
      - uses: ./setup
        with:
          node-version: ${{ matrix.cfg.node }}
`,
		"6 runtime node@ ?not resolved statically: ${{ matrix.cfg.node }} via matrix.cfg.node",
		"7 runtime node@24.1.0 via matrix.cfg.node")
}

func TestInnermostEnvWins(t *testing.T) {
	const workflow = `env:
  NODE: 26.1.0
jobs:
  a:
    %s
    steps:
      - uses: ./setup
        %s
        with:
          node-version: ${{ env.NODE }}
`
	for name, tc := range map[string]struct{ job, step, want string }{
		"workflow":             {"name: x", "name: x", "2 runtime node@26.1.0 via env.NODE"},
		"job":                  {"env: {NODE: 26.2.0}", "env: {OTHER: x}", "5 runtime node@26.2.0 via env.NODE"},
		"step":                 {"env: {NODE: 26.2.0}", "env: {NODE: 26.3.0}", "8 runtime node@26.3.0 via env.NODE"},
		"inner not a literal":  {"name: x", `env: {NODE: "${{ vars.N }}"}`, "8 runtime node@ ?not resolved statically: ${{ vars.N }} via env.NODE"},
		"inner map not static": {`env: "${{ fromJSON(vars.E) }}"`, "name: x", "10 runtime node@ ?not resolved statically: ${{ env.NODE }}"},
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, workflowFile, fmt.Sprintf(workflow, tc.job, tc.step), tc.want)
		})
	}
}

func TestMultiLineEnvValueGivesOneRuntimePerLine(t *testing.T) {
	expect(t, workflowFile, `env:
  PYTHON: |
    3.11
    3.12
jobs:
  a:
    steps:
      - uses: ./setup
        with:
          python-version: ${{ env.PYTHON }}
`,
		"3 runtime python@3.11 via env.PYTHON",
		"4 runtime python@3.12 via env.PYTHON")
}

func TestInputsResolveToTheirDefaults(t *testing.T) {
	const unknown = "20 runtime node@ ?not resolved statically: ${{ inputs.node }}"
	for name, tc := range map[string]struct {
		call, dispatch string
		want           []string
	}{
		"called":        {"default: 26.1.0", "", []string{"6 runtime node@26.1.0 via inputs.node"}},
		"both":          {"default: 26.1.0", "default: 26.2.0", []string{"6 runtime node@26.1.0 via inputs.node", "10 runtime node@26.2.0 via inputs.node"}},
		"one without":   {"default: 26.1.0", "required: true", []string{"6 runtime node@26.1.0 via inputs.node", unknown + " via inputs.node"}},
		"empty default": {`default: ""`, "", []string{unknown + " via inputs.node"}},
	} {
		t.Run(name, func(t *testing.T) {
			dispatch := "\n\n\n\n\n"
			if tc.dispatch != "" {
				dispatch = "\n  workflow_dispatch:\n    inputs:\n      node:\n        " + tc.dispatch + "\n"
			}
			content := "on:\n  workflow_call:\n    inputs:\n      node:\n        type: string\n        " + tc.call + dispatch +
				"\n\n\njobs:\n  a:\n    steps:\n      - uses: ./setup\n        with:\n\n          node-version: ${{ inputs.node }}\n"
			expect(t, workflowFile, content, tc.want...)
		})
	}
}

func TestTwoExpressionsGiveEveryCombinationOnTheUsingLine(t *testing.T) {
	components, warnings := extract(t, workflowFile, `jobs:
  a:
    env:
      VARIANT: slim
    strategy:
      matrix:
        node: [24, 26.1.0]
        os: [bookworm]
    container: node:${{ matrix.node }}-${{ matrix.os }}-${{ env.VARIANT }}
`)

	compare(t, components, []string{
		"9 image node@24-bookworm-slim via matrix.node, matrix.os, env.VARIANT",
		"9 image node@26.1.0-bookworm-slim via matrix.node, matrix.os, env.VARIANT",
	})
	if len(warnings) != 0 || len(components) == 0 || components[0].Raw != "node:${{ matrix.node }}-${{ matrix.os }}-${{ env.VARIANT }}" {
		t.Errorf("got %+v, %+v", components, warnings)
	}
}

func numbers(n int) string {
	var list []string
	for i := range n {
		list = append(list, fmt.Sprint(i))
	}
	return "[" + strings.Join(list, ", ") + "]"
}

func TestMoreThan64CombinationsAreUnresolved(t *testing.T) {
	const workflow = `jobs:
  a:
    strategy:
      matrix:
        major: %s
        minor: %s
    container: node:${{ matrix.major }}.${{ matrix.minor }}
`
	components, _ := extract(t, workflowFile, fmt.Sprintf(workflow, numbers(8), numbers(8)))
	if len(components) != 64 {
		t.Errorf("got %d components, want 64", len(components))
	}
	expect(t, workflowFile, fmt.Sprintf(workflow, numbers(8), numbers(9)), "7 image node@ ?tag not resolved statically")
}

func TestLongMatrixListIsReadInFull(t *testing.T) {
	for container, prefix := range map[string]string{"${{ matrix.v }}": "node:", "node:${{ matrix.v }}-slim": ""} {
		var list strings.Builder
		for i := range 70 {
			fmt.Fprintf(&list, "          - \"%s26.%d.0\"\n", prefix, i)
		}

		components, warnings := extract(t, workflowFile,
			"jobs:\n  a:\n    strategy:\n      matrix:\n        v:\n"+list.String()+"    container: "+container+"\n")

		if len(components) != 70 || len(warnings) != 0 {
			t.Errorf("%s: got %d components and %+v", container, len(components), warnings)
		}
	}
}

func TestOtherExpressionsAreUnresolved(t *testing.T) {
	for _, expression := range []string{
		"${{ fromJSON(vars.X).node }}", "${{ needs.a.outputs.node }}", "${{ vars.NODE }}", "${{ secrets.NODE }}",
		"${{ env.NODE || '26' }}", "${{ matrix.cfg.node }}", "${{ env.A.NODE }}", "${{ env.MISSING }}", "${{ format('}}{0}', env.NODE) }}",
		"${{ env.NODE", "26.${{ vars.MINOR }}",
	} {
		t.Run(expression, func(t *testing.T) {
			expect(t, workflowFile, "env:\n  NODE: 26.1.0\n"+steps("      - uses: ./setup\n        with:\n          node-version: "+expression+"\n"),
				"8 runtime node@ ?not resolved statically: "+expression)
		})
	}
}

func TestImageKeepsItsNameWhenOnlyTheTagIsUnresolved(t *testing.T) {
	components, _ := extract(t, workflowFile, "jobs:\n  a:\n    container: ${{ vars.REGISTRY }}/node:${{ vars.TAG }}\n")

	compare(t, components, []string{"3 image node@ ?tag not resolved statically"})
	if len(components) == 1 && components[0].Raw != "${{ vars.REGISTRY }}/node:${{ vars.TAG }}" {
		t.Errorf("got raw %q", components[0].Raw)
	}
}

func TestUnresolvedImageNameIsANote(t *testing.T) {
	for name, tc := range map[string]struct {
		job     string
		line    int
		message string
	}{
		"expression":        {"container: ${{ vars.IMAGE }}:26", 3, "${{ vars.IMAGE }}:26"},
		"matrix object":     {"container: ${{ matrix.c }}\n    strategy: {matrix: {c: [{image: node}]}}", 4, "${{ matrix.c }}"},
		"input default":     {"container: ${{ inputs.image }}\non: {workflow_call: {inputs: {image: {default: ''}}}}", 3, "${{ inputs.image }}"},
		"service map":       {"services: ${{ fromJSON(vars.S) }}", 3, "${{ fromJSON(vars.S) }}"},
		"not a valid image": {"container: node 26", 3, "node 26"},
	} {
		t.Run(name, func(t *testing.T) {
			expectWarning(t, workflowFile, "jobs:\n  a:\n    "+tc.job+"\n", model.NoteUnresolved, tc.line, tc.message)
		})
	}
}

func TestLongExpressionIsCut(t *testing.T) {
	components, _ := extract(t, workflowFile,
		steps("      - uses: ./setup\n        with:\n          node-version: ${{ vars."+strings.Repeat("é", 300)+" }}\n"))

	if len(components) != 1 || len(components[0].Spec.Reason()) > 250 || !strings.HasSuffix(components[0].Raw, "é") {
		t.Errorf("got %+v", components)
	}
}
