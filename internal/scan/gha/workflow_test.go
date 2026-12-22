// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/gha"
)

func TestContainerAndServiceImagesAreReported(t *testing.T) {
	expect(t, workflowFile, `jobs:
  short:
    container: node:26.15.1-bookworm
  long:
    container:
      image: ghcr.io/acme/node:24
      options: --cpus 1
    services:
      postgres:
        image: postgres:16.4
      redis:
        image: redis
`,
		"3 image node@26.15.1-bookworm",
		"6 image node@24",
		"10 image postgres@16.4",
		"12 image redis@ ?no tag (defaults to latest)")
}

func TestStepsOfAParallelGroupAreRead(t *testing.T) {
	expect(t, workflowFile, steps(`      - env: {NODE: 26.1.0}
        parallel:
          - uses: actions/setup-node@v4
            with:
              node-version: ${{ env.NODE }}
          - run: make
            background: true
      - uses: actions/cache@v4
`),
		"6 gha-action actions/setup-node@v4",
		"4 runtime node@26.1.0 via env.NODE",
		"11 gha-action actions/cache@v4")
}

func TestEmptyContainerMeansTheJobRunsOnTheHost(t *testing.T) {
	expect(t, workflowFile, `jobs:
  a:
    container: ""
  b:
    container:
  c:
    strategy:
      matrix:
        image: ["", "node:26.1.0"]
    container: ${{ matrix.image }}
`, "9 image node@26.1.0 via matrix.image")
}

func TestVersionInputsOfStepsAreRuntimes(t *testing.T) {
	expect(t, workflowFile, steps(`      - uses: ./setup
        with:
          node-version: 26
          go-version: '1.26.3'
          python-version: 3.10
          php-version: "8.2"
          cache: npm
`),
		"6 runtime node@26",
		"7 runtime go@1.26.3",
		"8 runtime python@3.10",
		"9 runtime php@8.2")
}

func TestVersionInputsOfOtherSetupActionsAreRuntimes(t *testing.T) {
	expect(t, workflowFile, steps(`      - uses: ./setup
        with:
          java-version: 8
          ruby-version: "3.0"
          dotnet-version: |
            6.0.x
            8.0.100
          bun-version: 1.0.0
          deno-version: v1.x
`),
		"6 runtime java@8",
		"7 runtime ruby@3.0",
		"9 runtime dotnet@6.0.x",
		"10 runtime dotnet@8.0.100",
		"11 runtime bun@1.0.0",
		"12 runtime deno@v1.x")
}

func TestInputNamesAreCaseInsensitive(t *testing.T) {
	expect(t, workflowFile, steps("      - uses: ./setup\n        with:\n          Node-Version: 26.1.0\n"),
		"6 runtime node@26.1.0")
}

func TestVersionInputsOfReusableWorkflowJobsAreRuntimes(t *testing.T) {
	expect(t, workflowFile, `jobs:
  call:
    strategy:
      matrix:
        node: [26.1.0]
    uses: ./.github/workflows/reusable.yml
    with:
      node-version: ${{ matrix.node }}
      python-version: "3.12"
`,
		"5 runtime node@26.1.0 via matrix.node",
		"9 runtime python@3.12")
}

func TestMultiLineVersionGivesOneRuntimePerLine(t *testing.T) {
	expect(t, workflowFile, steps(`      - uses: ./setup
        with:
          python-version: |
            3.11
            3.12

            ${{ fromJSON(vars.PYTHON) }}
            pypy3.10
`),
		"7 runtime python@3.11",
		"8 runtime python@3.12",
		"10 runtime python@ ?not resolved statically: ${{ fromJSON(vars.PYTHON) }}",
		`11 runtime python@pypy3.10 ?unrecognised version "pypy3.10"`)
}

func TestVersionThatCannotBeReadIsUnknown(t *testing.T) {
	for name, tc := range map[string]struct{ value, want string }{
		"alias":        {"lts/*", `node@lts/* ?"lts/*" is an alias, not a pinned version`},
		"empty string": {`""`, "node@ ?no version given"},
		"no value":     {"", "node@ ?no version given"},
		"null":         {"null", "node@ ?no version given"},
		"list":         {"[24, 26]", "node@ ?not resolved statically: a list or mapping"},
		"placeholder":  {`"{{ node_version }}"`, "node@{{ node_version }} ?not resolved statically"},
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, workflowFile, steps("      - uses: ./setup\n        with:\n          node-version: "+tc.value+"\n"),
				"6 runtime "+tc.want)
		})
	}
}

func TestVersionFilesAreLeftToTheManifestExtractor(t *testing.T) {
	expect(t, workflowFile, steps(`      - uses: ./setup
        with:
          node-version-file: .nvmrc
          go-version-file: go.mod
          python-version-file: .python-version
`))
}

func TestAnchorsAndAliasesAreFollowed(t *testing.T) {
	expect(t, workflowFile, `env:
  NODE: &node 26.1.0
jobs:
  a:
    container: &image
      image: node:26.2.0
    steps: &steps
      - &setup
        uses: actions/setup-node@v4
        with:
          node-version: *node
  b:
    container: *image
    steps:
      - *setup
`,
		"6 image node@26.2.0",
		"9 gha-action actions/setup-node@v4",
		"2 runtime node@26.1.0",
		"6 image node@26.2.0",
		"9 gha-action actions/setup-node@v4",
		"2 runtime node@26.1.0")
}

func TestMergeKeysAreFollowedAndOwnKeysWin(t *testing.T) {
	expect(t, workflowFile, `defaults: &defaults
  container: node:26.1.0
  services:
    db: {image: "postgres:16"}
jobs:
  a:
    <<: *defaults
    container: node:24.1.0
  b:
    <<: [*defaults]
`,
		"8 image node@24.1.0",
		"4 image postgres@16",
		"2 image node@26.1.0",
		"4 image postgres@16")
}

func TestAliasBombEndsWithAWarning(t *testing.T) {
	bomb := "x: &s\n" + strings.Repeat("  - uses: actions/checkout@v4\n", 2000) + "jobs:\n" +
		strings.Repeat("  j:\n    steps: *s\n", 2000)

	_, warnings := extract(t, workflowFile, bomb)

	if len(warnings) != 1 || warnings[0].Code != model.WarnParse ||
		warnings[0].Message != "document too large or too deeply aliased" {
		t.Errorf("got %+v", warnings)
	}
}

func TestHugeAliasedScalarEndsWithAWarning(t *testing.T) {
	bomb := "x: &v \"${{ env.A }}" + strings.Repeat("1", 1<<20) + "\"\njobs:\n  j:\n    steps:\n" +
		strings.Repeat("      - uses: *v\n", 5000)

	_, warnings := gha.Extract(repoOf(map[string]string{workflowFile: bomb}))

	if len(warnings) == 0 || warnings[len(warnings)-1].Code != model.WarnParse {
		t.Errorf("got %d warnings, want the last one to be a parse error", len(warnings))
	}
}

func TestSelfReferenceDoesNotHang(t *testing.T) {
	for name, content := range map[string]string{
		"merge":    "jobs: &j\n  <<: *j\n  a:\n    container: node:26.1.0\n",
		"jobs":     "jobs: &j\n  a: *j\n  b:\n    container: node:26.1.0\n",
		"parallel": "jobs:\n  a:\n    container: node:26.1.0\n    steps: &s\n      - parallel: *s\n      - parallel: *s\n",
		"steps":    "jobs:\n  a:\n    container: node:26.1.0\n    steps: &s [*s]\n",
	} {
		t.Run(name, func(t *testing.T) {
			components, _ := extract(t, workflowFile, content)

			if len(components) != 1 {
				t.Errorf("got %+v", components)
			}
		})
	}
}

func TestWorkflowThatIsNotYAMLIsAParseErrorAndOtherFilesAreRead(t *testing.T) {
	repo := repoOf(map[string]string{
		".github/workflows/bad.yml":  "jobs:\n  a:\n    steps:\n      - uses: [\n",
		".github/workflows/good.yml": "jobs:\n  a:\n    container: node:26.1.0\n",
		"deploy.yml":                 "jobs: {a: {container: \"node:26.1.0\"}}\n",
	})

	components, warnings := gha.Extract(repo)

	compare(t, components, []string{"3 image node@26.1.0"})
	if len(warnings) != 1 || warnings[0].Code != model.WarnParse ||
		warnings[0].File != ".github/workflows/bad.yml" || warnings[0].Line == 0 || !warnings[0].Incomplete() {
		t.Errorf("got %+v", warnings)
	}
}

func TestWorkflowWhoseRootIsNotAMappingIsAParseError(t *testing.T) {
	expectWarning(t, workflowFile, "# template\n- jobs\n", model.WarnParse, 2, "not a mapping")
}

func TestEmptyFilesGiveNothing(t *testing.T) {
	for _, content := range []string{"", "# nothing here\n", "---\n", "jobs:\n"} {
		expect(t, workflowFile, content)
	}
}

func TestDocumentAfterASeparatorIsReadToo(t *testing.T) {
	expect(t, workflowFile, "---\nname: a\n---\njobs:\n  a:\n    container: node:26.1.0\n", "6 image node@26.1.0")
}

func TestUnreadableFileIsAWarning(t *testing.T) {
	repo := repoOf(map[string]string{workflowFile: ""})
	repo.Read = func(string) ([]byte, error) { return nil, errors.New("disk on fire") }

	_, warnings := gha.Extract(repo)

	if len(warnings) != 1 || warnings[0].Code != model.WarnRead || warnings[0].File != workflowFile {
		t.Errorf("got %+v", warnings)
	}
}

func TestPaymentsWorkflowOfTheExampleFleet(t *testing.T) {
	expect(t, workflowFile, `name: ci
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    container: node:26.15.1-bookworm
    services:
      postgres:
        image: postgres:16.4
    strategy:
      matrix:
        node: ["24.11.0", "26.14.0", "26.x"]
    steps:
      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683 # v4.2.2
      - uses: actions/setup-node@v5
        with:
          node-version: ${{ matrix.node }}
      - uses: docker/build-push-action@v6
      - uses: actions/upload-artifact@v6
`,
		"6 image node@26.15.1-bookworm",
		"9 image postgres@16.4",
		"14 gha-action actions/checkout@"+checkoutSHA+" via version from the comment after the pinned commit",
		"15 gha-action actions/setup-node@v5",
		"12 runtime node@24.11.0 via matrix.node",
		"12 runtime node@26.14.0 via matrix.node",
		"12 runtime node@26.x via matrix.node",
		"18 gha-action docker/build-push-action@v6",
		"19 gha-action actions/upload-artifact@v6")
}
