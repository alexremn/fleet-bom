// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/gha"
)

const reusableFile = ".github/workflows/reusable.yml"

// reusable declares "node" with the given text and uses it on line 10.
func reusable(declaration string) string {
	return "on:\n  workflow_call:\n    inputs:\n      node: {" + declaration + "}\njobs:\n  a:\n    steps:\n" +
		"      - uses: ./other\n        with:\n          node-version: ${{ inputs.node }}\n"
}

// expectFiles is expect for several files; every line starts with its file.
func expectFiles(t *testing.T, files map[string]string, want ...string) {
	t.Helper()
	components, warnings := gha.Extract(repoOf(files))
	var got []string
	for _, c := range components {
		got = append(got, c.File+":"+show(c))
	}
	if len(warnings) != 0 || !slices.Equal(got, want) {
		t.Errorf("warnings: %+v\n got: %s\nwant: %s", warnings, strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

func TestInputTakesTheValuesOfItsCallers(t *testing.T) {
	expectFiles(t, map[string]string{
		workflowFile: `jobs:
  a:
    uses: ./.github/workflows/reusable.yml
    with:
      Node: 26.1.0
  b:
    uses: $/.github/workflows/reusable.yml
    with: {node: 26.2.0}
  c:
    uses: acme/other/.github/workflows/reusable.yml@v1
    with: {node: 26.3.0}
`,
		reusableFile: reusable("default: 24.1.0"),
	},
		".github/workflows/ci.yml:10 gha-action acme/other/.github/workflows/reusable.yml@v1",
		".github/workflows/reusable.yml:4 runtime node@24.1.0 via inputs.node",
		".github/workflows/ci.yml:5 runtime node@26.1.0 via inputs.node passed by .github/workflows/ci.yml:5",
		".github/workflows/ci.yml:8 runtime node@26.2.0 via inputs.node passed by .github/workflows/ci.yml:8")
}

func TestLocalActionTakesTheValuesOfTheStepsThatUseIt(t *testing.T) {
	action := "inputs: {node: {required: true}}\nruns:\n  using: composite\n  steps:\n    - with: {node-version: \"${{ inputs.node }}\"}\n"
	for uses, file := range map[string]string{
		"./.github/actions/run":  ".github/actions/run/action.yml",
		"./.github/actions/run/": ".github/actions/run/action.yaml",
		"$/tools/run":            "tools/run/action.yml",
		"./":                     "action.yml",
	} {
		t.Run(uses, func(t *testing.T) {
			expectFiles(t, map[string]string{
				workflowFile: steps("      - uses: " + uses + "\n        with:\n          node: 26.1.0\n"),
				file:         action,
			}, ".github/workflows/ci.yml:6 runtime node@26.1.0 via inputs.node passed by .github/workflows/ci.yml:6")
		})
	}
}

func TestCallerThatOmitsAnInputWithoutDefaultLeavesItUnknown(t *testing.T) {
	expectFiles(t, map[string]string{
		workflowFile: "jobs:\n  a:\n    uses: ./.github/workflows/reusable.yml\n  b:\n    uses: ./.github/workflows/reusable.yml\n    with: {node: 26.1.0}\n",
		reusableFile: reusable("type: string"),
	},
		".github/workflows/reusable.yml:10 runtime node@ ?not resolved statically: ${{ inputs.node }} via inputs.node",
		".github/workflows/ci.yml:6 runtime node@26.1.0 via inputs.node passed by .github/workflows/ci.yml:6")
}

func TestExpressionOfACallerIsResolvedInItsOwnContext(t *testing.T) {
	const passed = " via inputs.node passed by .github/workflows/ci.yml:10"
	for name, tc := range map[string]struct {
		value string
		want  []string
	}{
		"matrix":  {"${{ matrix.node }}", []string{"7 runtime node@26.1.0" + passed, "7 runtime node@26.2.0" + passed}},
		"default": {"${{ inputs.n }}", []string{"1 runtime node@26.4.0" + passed}},
		"partial": {"26.${{ matrix.minor }}", []string{"10 runtime node@26.9" + passed}},
		"unknown": {"${{ needs.x.outputs.v }}", []string{"10 runtime node@ ?not resolved statically: ${{ needs.x.outputs.v }}" + passed}},
	} {
		t.Run(name, func(t *testing.T) {
			want := []string{".github/workflows/reusable.yml:4 runtime node@24.1.0 via inputs.node"}
			for _, line := range tc.want {
				want = append(want, ".github/workflows/ci.yml:"+line)
			}
			expectFiles(t, map[string]string{
				workflowFile: "on: {workflow_call: {inputs: {n: {default: 26.4.0}}}}\njobs:\n  a:\n    uses: ./.github/workflows/reusable.yml\n" +
					"    strategy:\n      matrix:\n        node: [26.1.0, 26.2.0]\n        minor: [9]\n    with:\n      node: " + tc.value + "\n",
				reusableFile: reusable("default: 24.1.0"),
			}, want...)
		})
	}
}

func TestChainOfCallersGivesAnUnknownVersion(t *testing.T) {
	expectFiles(t, map[string]string{
		".github/workflows/a.yml": "jobs:\n  a:\n    uses: ./.github/workflows/b.yml\n    with: {n: 26.1.0}\n",
		".github/workflows/b.yml": "on: {workflow_call: {inputs: {n: {default: 24.2.0}}}}\njobs:\n  a:\n    uses: ./.github/workflows/reusable.yml\n    with: {node: \"${{ inputs.n }}\"}\n",
		reusableFile:              reusable("default: 24.1.0"),
	},
		".github/workflows/reusable.yml:4 runtime node@24.1.0 via inputs.node",
		".github/workflows/b.yml:1 runtime node@24.2.0 via inputs.node passed by .github/workflows/b.yml:5",
		".github/workflows/b.yml:5 runtime node@ ?not resolved statically: ${{ inputs.n }} via inputs.node passed by .github/workflows/b.yml:5")
}

func TestActionThatCallsItselfDoesNotHang(t *testing.T) {
	components, _ := gha.Extract(repoOf(map[string]string{
		"action.yml": "inputs: {node: {default: 26.1.0}}\nruns:\n  steps:\n    - uses: ./\n      with:\n        node: ${{ inputs.node }}\n        node-version: ${{ inputs.node }}\n",
	}))

	if len(components) == 0 || components[0].Version != "26.1.0" {
		t.Errorf("got %+v", components)
	}
}

func TestManyCallersOfManyStepsEndWithAWarning(t *testing.T) {
	_, warnings := gha.Extract(repoOf(map[string]string{
		workflowFile: steps(strings.Repeat("      - uses: ./\n        with: {node: 26.1.0}\n", 5000)),
		"action.yml": "inputs: {node: {default: 24}}\nruns:\n  steps:\n" +
			strings.Repeat("    - with: {node-version: \"${{ inputs.node }}\"}\n", 5000),
	}))

	if len(warnings) != 1 || warnings[0].Code != model.WarnParse || warnings[0].File != "action.yml" {
		t.Errorf("got %+v", warnings)
	}
}

func TestCallerValueInsideATextIsReportedOnTheUsingLine(t *testing.T) {
	expectFiles(t, map[string]string{
		workflowFile: "jobs:\n  a:\n    uses: ./.github/workflows/reusable.yml\n    with: {tag: 26.1.0}\n",
		reusableFile: "on: {workflow_call: {inputs: {tag: {default: 24.1.0}}}}\njobs:\n  a:\n    container: node:${{ inputs.tag }}-alpine\n",
	},
		".github/workflows/reusable.yml:4 image node@24.1.0-alpine via inputs.tag",
		".github/workflows/reusable.yml:4 image node@26.1.0-alpine via inputs.tag passed by .github/workflows/ci.yml:4")
}

func TestUnresolvedImageOfACallerIsANoteInTheCallersFile(t *testing.T) {
	_, warnings := gha.Extract(repoOf(map[string]string{
		workflowFile: "jobs:\n  a:\n    uses: ./.github/workflows/reusable.yml\n    with: {image: \"${{ vars.IMAGE }}\"}\n",
		reusableFile: "on: {workflow_call: {inputs: {image: {required: true}}}}\njobs:\n  a:\n    container: ${{ inputs.image }}\n",
	}))

	if len(warnings) != 1 || warnings[0].File != workflowFile || warnings[0].Line != 4 || warnings[0].Code != model.NoteUnresolved {
		t.Errorf("got %+v", warnings)
	}
}

func TestChoiceInputTakesEveryOption(t *testing.T) {
	const workflow = `on:
  workflow_dispatch:
    inputs:
      node:
        type: choice
        %default
        options:
          - 24.1.0
          - 26.1.0
jobs:
  a:
    steps:
      - uses: ./setup
        with:
          node-version: ${{ inputs.node }}
`
	for _, line := range []string{"default: 24.1.0", "required: true"} {
		want := []string{"8 runtime node@24.1.0 via inputs.node", "9 runtime node@26.1.0 via inputs.node"}
		if strings.HasPrefix(line, "default") {
			want = append([]string{"6 runtime node@24.1.0 via inputs.node"}, want...)
		}
		expect(t, workflowFile, strings.Replace(workflow, "%default", line, 1), want...)
	}
}
