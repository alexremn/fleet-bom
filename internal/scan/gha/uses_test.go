// SPDX-License-Identifier: Apache-2.0

package gha_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestUsesReadsTheVersionFromTheRef(t *testing.T) {
	for name, tc := range map[string]struct{ uses, want string }{
		"floating major":        {"actions/checkout@v4", "4 gha-action actions/checkout@v4"},
		"exact tag":             {"actions/checkout@v4.2.2", "4 gha-action actions/checkout@v4.2.2"},
		"branch":                {"actions/checkout@main", `4 gha-action actions/checkout@main ?"main" is not a version`},
		"branch with a slash":   {"pypa/gh-action-pypi-publish@release/v1", "4 gha-action pypa/gh-action-pypi-publish@release/v1"},
		"monorepo tag":          {"acme/actions/login@login/v0.3.1", "4 gha-action acme/actions/login@login/v0.3.1"},
		"issue in a branch":     {"acme/tool@fix/12-crash", `4 gha-action acme/tool@fix/12-crash ?"fix/12-crash" is not a version`},
		"number in a branch":    {"acme/tool@fix/123", `4 gha-action acme/tool@fix/123 ?"fix/123" is not a version`},
		"sub-path":              {"actions/cache/restore@v4", "4 gha-action actions/cache/restore@v4"},
		"upper case":            {"Azure/Setup-Helm@v4", "4 gha-action azure/setup-helm@v4"},
		"quoted":                {`"actions/checkout@v4"`, "4 gha-action actions/checkout@v4"},
		"no ref":                {"actions/checkout", "4 gha-action actions/checkout@ ?no version given"},
		"short commit":          {"actions/checkout@8ade135", `4 gha-action actions/checkout@8ade135 ?"8ade135" is not a version`},
		"expression in the ref": {"actions/checkout@${{ vars.REF }}", "4 gha-action actions/checkout@ ?not resolved statically: actions/checkout@${{ vars.REF }}"},
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, workflowFile, steps("      - uses: "+tc.uses+"\n"), tc.want)
		})
	}
}

func TestFloatingMajorIsNotAnExactVersion(t *testing.T) {
	components, _ := extract(t, workflowFile, steps("      - uses: actions/checkout@v4\n"))

	if len(components) != 1 || components[0].Spec.Exact() || components[0].Raw != "actions/checkout@v4" {
		t.Errorf("got %+v", components)
	}
}

func TestPinnedCommitTakesItsVersionFromTheComment(t *testing.T) {
	for _, comment := range []string{"# v4.2.2", "#v4.2.2", "# tag=v4.2.2", "# pin@v4.2.2", "# v4.2.2 (2024-10-23)", "# checkout/v4.2.2"} {
		t.Run(comment, func(t *testing.T) {
			content := steps("      - uses: actions/checkout@" + checkoutSHA + " " + comment + "\n" +
				"        with:\n          fetch-depth: 0\n")

			components, _ := extract(t, workflowFile, content)

			compare(t, components, []string{"4 gha-action actions/checkout@" + checkoutSHA +
				" via version from the comment after the pinned commit"})
			if len(components) == 1 && !components[0].Spec.Exact() {
				t.Errorf("the version is not exact: %+v", components[0].Spec)
			}
		})
	}
}

func TestPinnedCommitWithoutAVersionCommentIsUnknown(t *testing.T) {
	for _, suffix := range []string{"", " # main", " # keep in sync with release.yml", " # https://github.com/actions/checkout/pull/4.2", "\n      # v4.2.2 belongs to the next step\n      - run: make",
		"\n# v4.2.2", "\n\n    # v4.2.2"} {
		t.Run(suffix, func(t *testing.T) {
			expect(t, workflowFile, steps("      - uses: actions/checkout@"+checkoutSHA+suffix+"\n"),
				"4 gha-action actions/checkout@"+checkoutSHA+" ?pinned to commit 11bd719; version unknown")
		})
	}
}

func TestCommentOfAQuotedPinnedCommitIsRead(t *testing.T) {
	expect(t, workflowFile, steps("      - uses: 'actions/checkout@"+checkoutSHA+"' # v4.2.2\r\n      - run: make\r\n"),
		"4 gha-action actions/checkout@"+checkoutSHA+" via version from the comment after the pinned commit")
}

func TestLocalActionsAndWorkflowsAreNotReported(t *testing.T) {
	expect(t, workflowFile, `jobs:
  build:
    steps:
      - uses: ./.github/actions/setup
      - uses: $/.github/actions/setup
  call:
    uses: ./.github/workflows/reusable.yml
  call-at-the-same-commit:
    uses: $/.github/workflows/reusable.yml
`)
}

func TestReusableWorkflowIsNamedByItsWholePath(t *testing.T) {
	expect(t, workflowFile, `jobs:
  call:
    uses: acme/shared/.github/workflows/Build.yml@v2.1.0
`, "3 gha-action acme/shared/.github/workflows/build.yml@v2.1.0")
}

func TestDockerStepIsAnImage(t *testing.T) {
	expect(t, workflowFile, steps("      - uses: docker://node:26.1.0-alpine\n      - uses: docker://ghcr.io/acme/tool@sha256:0123\n"),
		"4 image node@26.1.0-alpine",
		"5 image tool@ ?pinned by digest only")
}

func TestActionNameFromAnExpressionIsANote(t *testing.T) {
	expectWarning(t, workflowFile, steps("      - uses: ${{ vars.ACTION }}@v4\n"),
		model.NoteUnresolved, 4, "${{ vars.ACTION }}@v4")
}
