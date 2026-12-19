// SPDX-License-Identifier: Apache-2.0

package manifest_test

import "testing"

func TestNodeVersionFileGivesItsFirstMeaningfulLine(t *testing.T) {
	for _, file := range []string{".nvmrc", ".node-version"} {
		for _, tc := range []struct {
			name, content string
			want          want
		}{
			{"exact", "26.1.0\n", want{version: "26.1.0", line: 1, in: "26.1.0", out: "26.1.1 26.0.9"}},
			{"v prefix", "v26.1.0", want{version: "v26.1.0", line: 1, in: "26.1.0", out: "26.1.1"}},
			{"major only", "26\n", want{version: "26", line: 1, in: "26.0.0 26.99.0", out: "27.0.0 25.0.0"}},
			{"alias", "lts/*\n", want{version: "lts/*", line: 1, reason: `"lts/*" is an alias, not a pinned version`}},
			{"named alias", "lts/Jod\n", want{version: "lts/Jod", line: 1, reason: `"lts/Jod" is an alias, not a pinned version`}},
			{"comment and blank lines first", "# pinned\n\n  \n26.1.0\n24.0.0\n", want{version: "26.1.0", line: 4, in: "26.1.0", out: "24.0.0"}},
			{"trailing comment", "26.1.0 # CVE\n", want{version: "26.1.0", line: 1, in: "26.1.0", out: "26.1.1"}},
			{"trailing whitespace", "26.1.0 \t \n", want{version: "26.1.0", line: 1, in: "26.1.0", out: "26.1.1"}},
			{"CRLF", "# pinned\r\n26.1.0\r\n", want{version: "26.1.0", line: 2, in: "26.1.0", out: "26.1.1"}},
			{"BOM", "\ufeff26.1.0\n", want{version: "26.1.0", line: 1, in: "26.1.0", out: "26.1.1"}},
			{"BOM before a comment", "\ufeff# pinned\n26.1.0\n", want{version: "26.1.0", line: 2, in: "26.1.0", out: "26.1.1"}},
			{"unreadable", "node-26.1.0\n", want{version: "node-26.1.0", line: 1, reason: `unrecognised version "node-26.1.0"`}},
			{"empty", "", want{line: 1, reason: "no version given"}},
			{"only a comment", "# todo\n", want{line: 1, reason: "no version given"}},
		} {
			t.Run(file+" "+tc.name, func(t *testing.T) {
				tc.want.name = "node"
				assertComponents(t, file, tc.content, tc.want)
			})
		}
	}
}

func TestPythonVersionFileGivesEveryLine(t *testing.T) {
	assertComponents(t, ".python-version", "\ufeff3.12.8\r\n# legacy\r\n\r\n3.11  # old jobs\r\npypy3.10-7.3.12\r\n",
		want{name: "python", version: "3.12.8", line: 1, in: "3.12.8", out: "3.12.9"},
		want{name: "python", version: "3.11", line: 4, in: "3.11.0 3.11.9", out: "3.12.0"},
		want{name: "python", version: "pypy3.10-7.3.12", line: 5, reason: `unrecognised version "pypy3.10-7.3.12"`},
	)
}

func TestAnEmptyPythonVersionFileIsAnUnknownVersion(t *testing.T) {
	assertComponents(t, ".python-version", "\n", want{name: "python", line: 1, reason: "no version given"})
}

func TestToolVersionsGivesOneComponentPerVersion(t *testing.T) {
	assertComponents(t, ".tool-versions", "\ufeff# tools\r\nnodejs 24.11.0\r\n\r\npython\t3.12.8 3.11.9  system # fallback\r\ngolang 1.26.3\r\nTerraform 1.9.0\r\n",
		want{name: "node", version: "24.11.0", line: 2, in: "24.11.0", out: "24.11.1"},
		want{name: "python", version: "3.12.8", line: 4, in: "3.12.8", out: "3.11.9"},
		want{name: "python", version: "3.11.9", line: 4, in: "3.11.9", out: "3.12.8"},
		want{name: "python", version: "system", line: 4, reason: `"system" is an alias, not a pinned version`},
		want{name: "go", version: "1.26.3", line: 5, in: "1.26.3", out: "1.26.4"},
		want{name: "terraform", version: "1.9.0", line: 6, in: "1.9.0", out: "1.9.1"},
	)
}

func TestToolVersionsThatAreNotVersionsAreUnknown(t *testing.T) {
	assertComponents(t, ".tool-versions", "nodejs ref:v26.1.0\nphp path:/opt/php-8.2\nruby\n",
		want{name: "node", version: "ref:v26.1.0", line: 1, reason: `unrecognised version "ref:v26.1.0"`},
		want{name: "php", version: "path:/opt/php-8.2", line: 2, reason: `unrecognised version "path:/opt/php-8.2"`},
		want{name: "ruby", line: 3, reason: "no version given"},
	)
}

// mise writes "core:node" for its built-in backend.
func TestToolVersionsCoreBackendIsTheRuntimeItself(t *testing.T) {
	assertComponents(t, ".tool-versions", "core:node 26.1.0\n", want{name: "node", version: "26.1.0", line: 1, in: "26.1.0", out: "26.1.1"})
}

func TestAnEmptyToolVersionsFileNamesNoTool(t *testing.T) {
	assertComponents(t, ".tool-versions", "# none\n")
}

// PowerShell 5 redirects as UTF-16; read as UTF-8 every name would be lost.
func TestAVersionFileThatIsNotUTF8TextIsAParseError(t *testing.T) {
	for _, file := range []string{".nvmrc", ".python-version", ".tool-versions"} {
		assertParseError(t, file, "\xff\xfen\x00o\x00d\x00e\x00 \x002\x006\x00", 1)
	}
}

// Read as a semver prerelease, "1.18.1-otp-27" would be clean for a rule that
// selects 1.18.1.
func TestABuildVariantInAVersionFileIsNotAPrerelease(t *testing.T) {
	assertComponents(t, ".tool-versions", "elixir 1.18.1-otp-27\nflutter 3.24.0-stable\nruby 3.4.0-preview1\n",
		want{name: "elixir", version: "1.18.1-otp-27", line: 1, in: "1.18.1", out: "1.18.1-otp-27"},
		want{name: "flutter", version: "3.24.0-stable", line: 2, in: "3.24.0", out: "3.24.1"},
		want{name: "ruby", version: "3.4.0-preview1", line: 3, in: "3.4.0-preview1", out: "3.4.0"},
	)
	assertComponents(t, ".nvmrc", "v26.1.0-musl\n", want{name: "node", version: "v26.1.0-musl", line: 1, in: "26.1.0", out: "26.1.1"})
}
