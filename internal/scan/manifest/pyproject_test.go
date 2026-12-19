// SPDX-License-Identifier: Apache-2.0

package manifest_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/manifest"
)

func TestPyprojectGivesRequiresPythonAndThePoetryConstraint(t *testing.T) {
	content := "[build-system]\nrequires = [\n  \"hatchling\",\n]\n\n[project]\nname = \"a\"\nrequires-python = \">=3.11,<3.13\"\n\n" +
		"[tool.poetry.dependencies]\nrequests = \"^2\"\npython = \"^3.12\"\n"
	wants := []want{
		{name: "python", version: ">=3.11,<3.13", line: 8, in: "3.11.0 3.12.9", out: "3.10.9 3.13.0"},
		{name: "python", version: "^3.12", line: 12, in: "3.12.0 3.14.0", out: "3.11.9 4.0.0"},
	}
	assertComponents(t, "pyproject.toml", content, wants...)
	assertComponents(t, "pyproject.toml", "\ufeff"+strings.ReplaceAll(content, "\n", "\r\n"), wants...)
}

func TestPyprojectRequiresPythonIsReadInEverySpellingOfTheKey(t *testing.T) {
	python := want{name: "python", version: ">=3.12", line: 2, in: "3.12.0 3.13.0", out: "3.11.9"}
	for _, content := range []string{
		"\nproject.requires-python = \">=3.12\"",
		"[project]\n\"requires-python\" = '>=3.12' # minimum",
		"\nproject = { name = \"a\", requires-python = \">=3.12\" }",
		"[project]\nrequires-python = \"\"\"\\\n  >=3.12\"\"\"",
	} {
		assertComponents(t, "pyproject.toml", content, python)
	}
}

func TestPyprojectPoetryConstraintIsReadInEveryShape(t *testing.T) {
	python := want{name: "python", version: "^3.12", line: 2, in: "3.12.0", out: "3.11.9"}
	for _, content := range []string{
		"[tool.poetry.dependencies]\npython = { extras = [\"x\"], version = \"^3.12\", optional = false }",
		"[tool.poetry.dependencies]\npython.version = \"^3.12\"",
		"[tool.poetry.dependencies]\nPython = \"^3.12\"",
		"[tool.poetry.dependencies.python]\nversion = \"^3.12\"",
		"[[tool.poetry.dependencies.python]]\nversion = \"^3.12\"",
		"[tool.poetry]\ndependencies = { python = \"^3.12\" }",
		"[tool]\npoetry.dependencies.python = [\"^3.12\"]",
	} {
		assertComponents(t, "pyproject.toml", content, python)
	}
}

func TestPyprojectPoetryArrayGivesEveryConstraint(t *testing.T) {
	assertComponents(t, "pyproject.toml", "[tool.poetry.dependencies]\npython = [\n"+
		"  { version = \"~3.9\", markers = \"sys_platform == 'win32'\" },\n  { version = \"^3.12\" },\n]\n",
		want{name: "python", version: "~3.9", line: 3, in: "3.9.1", out: "3.10.0"},
		want{name: "python", version: "^3.12", line: 4, in: "3.12.0", out: "3.11.9"},
	)
}

func TestPyprojectPythonWithoutAReadableVersionIsUnknown(t *testing.T) {
	for _, content := range []string{
		"[tool.poetry.dependencies]\npython = { markers = \"x\", optional = true }",
		"[tool.poetry.dependencies]\npython = {}",
		"[tool.poetry.dependencies]\npython = []",
		"[project]\nrequires-python = \"\"",
		"[project]\nrequires-python = []",
		"[project]\ndynamic = [\"version\", \"requires-python\"]",
	} {
		comps := extract(t, "pyproject.toml", content)
		if len(comps) != 1 {
			t.Errorf("%q: got %+v", content, comps)
			continue
		}
		c := comps[0]
		if c.Name != "python" || c.Version != "" || c.Line != 2 || c.Spec.Known() || c.Spec.Reason() == "" {
			t.Errorf("%q: got %+v", content, c)
		}
	}
}

func TestPyprojectRequiresPythonOfAnotherTypeIsStillRead(t *testing.T) {
	assertComponents(t, "pyproject.toml", "[project]\nrequires-python = 3.12\n",
		want{name: "python", version: "3.12", line: 2, in: "3.12.9", out: "3.13.0"})
}

func TestPyprojectWithoutAPythonVersionGivesNothing(t *testing.T) {
	assertComponents(t, "pyproject.toml", "[project]\nname = \"a\"\ndynamic = [\"version\"]\n[tool.x]\nrequires-python = \"3\"\n"+
		"[tool.poetry.dependencies]\npython-dateutil = \"^2\"\n")
	assertComponents(t, "pyproject.toml", "")
}

func TestMalformedTOMLIsAParseErrorWithALine(t *testing.T) {
	assertParseError(t, "pyproject.toml", "[project]\nname = \"a\"\nversion = \n", 3)
	assertParseError(t, "pyproject.toml", "[project]\r\nname = \"a\"\r\n<<<<<<< HEAD\r\n", 3)
	assertParseError(t, "pyproject.toml", "[project]\nname = \"a", 2)
}

func TestPyprojectKeepsWhatItReadBeforeASyntaxError(t *testing.T) {
	comps, warnings := manifest.Extract(repo(map[string]string{
		"pyproject.toml": "[project]\nrequires-python = \">=3.12\"\nname = a\n",
	}))
	if len(comps) != 1 || comps[0].Version != ">=3.12" || comps[0].File != "pyproject.toml" {
		t.Errorf("got components %+v", comps)
	}
	if len(warnings) != 1 || warnings[0].Code != model.WarnParse || warnings[0].Line != 3 {
		t.Errorf("got warnings %+v", warnings)
	}
}
