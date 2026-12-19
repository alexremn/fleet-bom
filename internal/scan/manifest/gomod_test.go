// SPDX-License-Identifier: Apache-2.0

package manifest_test

import "testing"

const (
	viaGo        = "go directive (minimum)"
	viaToolchain = "toolchain directive (minimum)"
)

func TestGoModWithoutToolchainGivesTheGoDirectiveAsAMinimum(t *testing.T) {
	assertComponents(t, "go.mod", "module example.com/a\n\ngo 1.26.0 // pinned\n",
		want{name: "go", version: "1.26.0", via: viaGo, line: 3, in: "1.26.0 1.26.9 1.27.0", out: "1.25.9"})
	assertComponents(t, "go.mod", "\ufeffmodule example.com/a\r\n\r\ngo 1.26\r\n",
		want{name: "go", version: "1.26", via: viaGo, line: 3, in: "1.26.0 1.27.0", out: "1.25.9"})
}

func TestGoModToolchainReplacesTheGoDirective(t *testing.T) {
	assertComponents(t, "go.mod", "module example.com/a\r\n\r\ngo 1.26.0\r\n\r\ntoolchain go1.26.3\r\n",
		want{name: "go", version: "1.26.3", via: viaToolchain, line: 5, in: "1.26.3 1.27.0", out: "1.26.2"})
}

func TestGoModDefaultToolchainMeansTheGoDirective(t *testing.T) {
	assertComponents(t, "go.mod", "module example.com/a\ngo 1.26.0\ntoolchain default\n",
		want{name: "go", version: "1.26.0", via: viaGo, line: 2, in: "1.26.0", out: "1.25.9"})
}

func TestGoModWithAnUnknownDirectiveFallsBackToTheGoDirective(t *testing.T) {
	assertComponents(t, "go.mod", "module example.com/a\n\nfuture thing\n\ngo 1.26.0\n\ntoolchain go1.26.3\n",
		want{name: "go", version: "1.26.0", via: viaGo, line: 5, in: "1.26.0 1.26.3", out: "1.25.9"})
}

func TestGoModPrereleaseIsUnknown(t *testing.T) {
	assertComponents(t, "go.mod", "module example.com/a\ngo 1.26rc1\n",
		want{name: "go", version: "1.26rc1", via: viaGo, line: 2, reason: `unrecognised version ">=1.26rc1"`})
}

func TestGoModWithoutAnyDirectiveIsAnUnknownVersion(t *testing.T) {
	assertComponents(t, "go.mod", "module example.com/a\n", want{name: "go", line: 1, reason: "no go directive"})
}

func TestMalformedGoModIsAParseErrorWithALine(t *testing.T) {
	assertParseError(t, "go.mod", "module example.com/a\n\ngo one\n", 3)
	assertParseError(t, "go.mod", "module example.com/a\n\nrequire (\n", 4)
}
