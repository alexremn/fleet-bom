// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"fmt"
	"strings"
	"testing"
)

// images returns a job with a container, line 3, and a matrix, from line 6 on.
func images(matrix, container string) string {
	return "jobs:\n  a:\n    container: " + container + "\n    strategy:\n      matrix:\n" + matrix
}

const pairs = `        include:
          - {name: php, tag: "8.3"}
          - {name: python, tag: "3.12"}
`

func TestKeysOfOneIncludeEntryStayTogetherInEveryString(t *testing.T) {
	const via = " via matrix.name, matrix.tag"
	for name, tc := range map[string]struct {
		job  string
		want []string
	}{
		"container": {"container: ${{ matrix.name }}:${{ matrix.tag }}", []string{"image php@8.3" + via, "image python@3.12" + via}},
		"service":   {"services: {x: {image: \"${{ matrix.name }}:${{ matrix.tag }}\"}}", []string{"image php@8.3" + via, "image python@3.12" + via}},
		"uses":      {"steps: [{uses: \"docker://${{ matrix.name }}:${{ matrix.tag }}\"}]", []string{"image php@8.3" + via, "image python@3.12" + via}},
		"with": {"steps: [{with: {php-version: \"${{ matrix.tag }}-${{ matrix.name }}\"}}]", []string{
			`runtime php@8.3-php ?unrecognised version "8.3-php" via matrix.tag, matrix.name`,
			`runtime php@3.12-python ?unrecognised version "3.12-python" via matrix.tag, matrix.name`}},
		"env": {"env: {I: \"${{ matrix.name }}\"}\n    steps: [{uses: \"docker://${{ env.I }}:${{ matrix.tag }}\"}]", []string{
			"image php@8.3 via env.I, matrix.name, matrix.tag", "image python@3.12 via env.I, matrix.name, matrix.tag"}},
	} {
		t.Run(name, func(t *testing.T) {
			line := 8 + strings.Count(tc.job, "\n") // the last line
			var want []string
			for _, w := range tc.want {
				want = append(want, fmt.Sprintf("%d %s", line, w))
			}
			expect(t, workflowFile, "jobs:\n  a:\n    strategy:\n      matrix:\n"+pairs+"    "+tc.job+"\n", want...)
		})
	}
}

func TestEnvValueFromTheMatrixIsReportedOnTheLineOfTheMatrixValue(t *testing.T) {
	expect(t, workflowFile, `jobs:
  a:
    strategy:
      matrix:
        node: [26.1.0, 24.1.0]
    env:
      NODE: ${{ matrix.node }}
    steps:
      - with: {node-version: "${{ env.NODE }}"}
`,
		"5 runtime node@26.1.0 via env.NODE, matrix.node",
		"5 runtime node@24.1.0 via env.NODE, matrix.node")
}

// The example of GitHub's documentation, with its six resulting jobs.
func TestIncludeFollowsTheDocumentedExample(t *testing.T) {
	const all = "x:${{ matrix.fruit }}.${{ matrix.animal }}.${{ matrix.color }}.${{ matrix.shape }}.end"

	components, _ := extract(t, workflowFile, images(`        fruit: [apple, pear]
        animal: [cat, dog]
        include:
          - color: green
          - color: pink
            animal: cat
          - fruit: apple
            shape: circle
          - fruit: banana
          - fruit: banana
            animal: cat
`, all))

	var got []string
	for _, c := range components {
		got = append(got, c.Version)
	}
	want := "apple.cat.pink.circle.end apple.dog.green.circle.end pear.cat.pink..end pear.dog.green..end banana....end banana.cat...end"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestValueRepeatedByAnIncludeEntryIsReportedOnBothLines(t *testing.T) {
	expect(t, workflowFile, images(`        node: [26.1.0]
        include:
          - node: 26.1.0
            os: alpine
`, "node:${{ matrix.node }}-${{ matrix.os }}")+`    steps:
      - with: {node-version: "${{ matrix.node }}"}
`,
		"3 image node@26.1.0-alpine via matrix.node, matrix.os",
		"6 runtime node@26.1.0 via matrix.node",
		"8 runtime node@26.1.0 via matrix.node")
}

func TestExcludedCombinationsDoNotRun(t *testing.T) {
	expect(t, workflowFile, images(`        node: [24, 26]
        os: [alpine, slim]
        exclude:
          - {node: 26, os: alpine}
          - os: slim
            node: 24
`, "node:${{ matrix.node }}-${{ matrix.os }}"),
		"3 image node@24-alpine via matrix.node, matrix.os",
		"3 image node@26-slim via matrix.node, matrix.os")
}

func TestExcludeThatMayNotMatchRemovesNothing(t *testing.T) {
	for name, exclude := range map[string]string{
		"another type":   `{node: "26"}`,
		"expression":     `{node: "${{ vars.N }}"}`,
		"unknown key":    "{node: 26, arch: arm64}",
		"no key":         "{}",
		"not a mapping":  `"${{ fromJSON(vars.X) }}"`,
		"another object": "{node: [26]}",
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, workflowFile, images("        node: [26]\n        exclude: ["+exclude+"]\n", "node:${{ matrix.node }}"),
				"3 image node@26 via matrix.node")
		})
	}
}

func TestExcludedValueIsBroughtBackByInclude(t *testing.T) {
	expect(t, workflowFile, images(`        node: [24, 26]
        exclude: [{node: 26}]
        include: [{node: 26, os: alpine}]
`, "node:${{ matrix.node }}${{ matrix.os }}"),
		"3 image node@24 via matrix.node",
		`3 image node@26alpine ?"26alpine" is not a version via matrix.node, matrix.os`)
}

func TestKeyThatACombinationLacksIsEmpty(t *testing.T) {
	expect(t, workflowFile, images(`        os: [linux]
        include:
          - variant: -slim
            os: linux
          - os: mac
`, "node:26${{ matrix.variant }}"),
		"3 image node@26-slim via matrix.variant",
		"3 image node@26")
}

func TestCombinationThatCannotNameAnImageIsLeftOut(t *testing.T) {
	expect(t, workflowFile, images("        tag: [\"26\", \"25\"]\n        include: [{tag: \"24\", name: node}, {tag: \"26\", name: node}]\n",
		"${{ matrix.name }}:${{ matrix.tag }}"),
		"3 image node@26 via matrix.name, matrix.tag",
		"3 image node@24 via matrix.name, matrix.tag")
}

func TestPartsOfTheMatrixThatAreExpressionsStayUnknown(t *testing.T) {
	const container = "node:${{ matrix.node }}-${{ matrix.os }}"
	for name, tc := range map[string]struct {
		matrix string
		want   []string
	}{
		"axis": {"{node: \"${{ fromJSON(vars.N) }}\", os: [slim]}", []string{
			"3 image node@ ?tag not resolved statically via matrix.node, matrix.os"}},
		"include": {"{node: [26], os: [slim], include: \"${{ fromJSON(vars.N) }}\"}", []string{
			"3 image node@26-slim via matrix.node, matrix.os",
			"3 image node@ ?tag not resolved statically via matrix.node, matrix.os"}},
		"whole": {"\"${{ fromJSON(vars.N) }}\"", []string{
			"3 image node@ ?tag not resolved statically"}},
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, workflowFile, "jobs:\n  a:\n    container: "+container+"\n    strategy: {matrix: "+tc.matrix+"}\n", tc.want...)
		})
	}
}

func TestInputsOfOneCallStayTogether(t *testing.T) {
	const passed = ".github/workflows/ci.yml:"
	expectFiles(t, map[string]string{
		workflowFile: `jobs:
  a:
    uses: ./.github/workflows/reusable.yml
    with: {name: node, tag: "26.1.0"}
  b:
    uses: ./.github/workflows/reusable.yml
    strategy:
      matrix:
        include:
          - {name: php, tag: "8.3"}
          - {name: python, tag: "3.12"}
    with:
      name: ${{ matrix.name }}
      tag: ${{ matrix.tag }}
`,
		reusableFile: "on: {workflow_call: {inputs: {name: {default: ruby}, tag: {default: \"3.4\"}}}}\njobs:\n  a:\n    container: ${{ inputs.name }}:${{ inputs.tag }}\n",
	},
		".github/workflows/reusable.yml:4 image ruby@3.4 via inputs.name, inputs.tag",
		".github/workflows/reusable.yml:4 image node@26.1.0 via inputs.name passed by "+passed+"4, inputs.tag passed by "+passed+"4",
		".github/workflows/reusable.yml:4 image php@8.3 via inputs.name passed by "+passed+"13, inputs.tag passed by "+passed+"14",
		".github/workflows/reusable.yml:4 image python@3.12 via inputs.name passed by "+passed+"13, inputs.tag passed by "+passed+"14")
}

func TestLongIncludeListIsReadInFull(t *testing.T) {
	var list strings.Builder
	for i := range 70 {
		fmt.Fprintf(&list, "          - {name: node, tag: 26.%d.0}\n", i)
	}

	components, warnings := extract(t, workflowFile, images("        include:\n"+list.String(), "${{ matrix.name }}:${{ matrix.tag }}"))

	if len(components) != 70 || len(warnings) != 0 {
		t.Errorf("got %d components and %+v", len(components), warnings)
	}
}

func TestIncludeEntriesSurviveTheBoundOnCombinations(t *testing.T) {
	expect(t, workflowFile, images("        major: "+numbers(9)+"\n        minor: "+numbers(8)+"\n        include: [{major: 26, minor: 1}]\n",
		"node:${{ matrix.major }}.${{ matrix.minor }}"),
		"3 image node@26.1 via matrix.major, matrix.minor",
		"3 image node@ ?tag not resolved statically")
}

func TestMatrixTooLargeToMultiplyKeepsTheListOfEachKey(t *testing.T) {
	matrix := "        node: " + numbers(50) + "\n        a: " + numbers(50) + "\n        b: " + numbers(50) + "\n"

	components, warnings := extract(t, workflowFile, images(matrix, "node:${{ matrix.node }}-slim"))
	if len(components) != 50 || len(warnings) != 0 {
		t.Errorf("got %d components and %+v", len(components), warnings)
	}

	components, _ = extract(t, workflowFile, images(matrix, "node:${{ matrix.a }}.${{ matrix.b }}"))
	if len(components) == 0 || components[0].Name != "node" || components[0].Spec.Known() {
		t.Errorf("got %+v", components)
	}
}
