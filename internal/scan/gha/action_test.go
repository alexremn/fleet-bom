// SPDX-License-Identifier: Apache-2.0

package gha_test

import "testing"

func TestCompositeActionStepsAreReadLikeWorkflowSteps(t *testing.T) {
	expect(t, actionFile, `name: setup
inputs:
  node-version:
    description: Node.js version
    default: "26.1.0"
  go-version:
    required: true
runs:
  using: composite
  steps:
    - uses: actions/setup-node@v4
      with:
        node-version: ${{ inputs.node-version }}
    - uses: actions/setup-go@v6
      with:
        go-version: ${{ inputs.go-version }}
    - uses: docker://alpine:3.20
    - run: make
      shell: bash
`,
		"11 gha-action actions/setup-node@v4",
		"5 runtime node@26.1.0 via inputs.node-version",
		"14 gha-action actions/setup-go@v6",
		"16 runtime go@ ?not resolved statically: ${{ inputs.go-version }} via inputs.go-version",
		"17 image alpine@3.20")
}

func TestJavaScriptActionReportsItsNodeVersion(t *testing.T) {
	for _, using := range []string{"node20", "'node20'", "Node20"} {
		expect(t, "action.yaml", "runs:\n  using: "+using+"\n  main: dist/index.js\n", "2 gha-runtime node@20")
	}
}

func TestDockerActionReportsOnlyARegistryImage(t *testing.T) {
	expect(t, "tools/action.yml", "runs:\n  using: docker\n  image: docker://node:26.1.0\n", "3 image node@26.1.0")
	expect(t, "tools/action.yml", "runs:\n  using: docker\n  image: Dockerfile\n")
}

func TestActionFileOfAnotherToolGivesNothing(t *testing.T) {
	expect(t, "game/action.yml", "- jump\n- run\n")
	expect(t, "game/action.yml", "runs: 12\n")
}
