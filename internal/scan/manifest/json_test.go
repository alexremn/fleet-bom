// SPDX-License-Identifier: Apache-2.0

package manifest_test

import "testing"

func TestPackageJSONGivesTheNodeEngine(t *testing.T) {
	node := want{name: "node", version: ">=26.0.0 <27", line: 4, in: "26.0.0 26.99.0", out: "25.9.9 27.0.0"}
	for name, content := range map[string]string{
		"spaces":  "{\n  \"name\": \"a\",\n  \"engines\": {\n    \"node\": \">=26.0.0 <27\",\n    \"npm\": \">=11\"\n  }\n}\n",
		"tabs":    "{\n\t\"name\": \"a\",\n\t\"engines\": {\n\t\t\"node\": \">=26.0.0 <27\"\n\t}\n}\n",
		"CRLF":    "{\r\n  \"name\": \"a\",\r\n  \"engines\": {\r\n    \"node\": \">=26.0.0 <27\"\r\n  }\r\n}\r\n",
		"BOM":     "\ufeff{\n\"name\": \"a\",\n\"engines\": {\n\"node\": \">=26.0.0 <27\"}}",
		"escapes": "{\n\"homepage\": \"https:\\/\\/x.dev \\ud83d\\ude00\",\n\"engines\": {\n\"node\": \">=26.0.0 \\u003c27\"}}",
	} {
		t.Run(name, func(t *testing.T) { assertComponents(t, "package.json", content, node) })
	}
}

func TestPackageJSONWithoutANodeEngineGivesNothing(t *testing.T) {
	for _, content := range []string{
		`{"name": "a", "dependencies": {"node": "26.1.0"}}`,
		`{"engines": {"npm": ">=11"}}`,
		`{"engines": ["npm >=11"]}`,
		`{"config": {"engines": {"node": "26"}}}`,
		`{}`,
	} {
		assertComponents(t, "package.json", content)
	}
}

func TestPackageJSONEngineThatIsNotAVersionIsUnknown(t *testing.T) {
	assertComponents(t, "package.json", `{"engines": {"node": "20 - 26"}}`,
		want{name: "node", version: "20 - 26", line: 1, reason: `unrecognised version "20 - 26"`})
	assertComponents(t, "package.json", `{"engines": {"node": ""}}`,
		want{name: "node", line: 1, reason: "no version given"})
}

func TestPackageJSONEngineOfAnotherShapeIsStillRead(t *testing.T) {
	node := want{name: "node", version: ">=26", line: 2, in: "26.0.0 30.0.0", out: "25.9.9"}
	for _, content := range []string{
		"{\"engines\":\n[\"node >=26\", \"npm >=11\"]}",
		"{\"engines\":\n[\"node>=26\"]}",
		"{\"engines\":\n\"node >=26\"}",
		"{\"engines\":\n\">=26\"}",
		"{\"engines\": {\"node\":\n[\">=26\"]}}",
		"{\"engines\":\n[{\"node\": \">=26\"}]}",
		"{\"engines\":\n[\"nodejs >=26\"]}",
		"{\"engines\": {\"node\":\n\" >=26\\n\"}}",
	} {
		assertComponents(t, "package.json", content, node)
	}
	assertComponents(t, "package.json", `{"engines": {"node": 26}}`,
		want{name: "node", version: "26", line: 1, in: "26.0.0 26.99.0", out: "27.0.0"})
}

func TestComposerJSONGivesRequireAndPlatform(t *testing.T) {
	assertComponents(t, "composer.json", "{\n  \"require\": {\n    \"php\": \"~8.2\",\n    \"ext-json\": \"*\"\n  },\n"+
		"  \"config\": {\n    \"platform\": {\n      \"php\": \"8.2.27\"\n    }\n  }\n}\n",
		want{name: "php", version: "~8.2", line: 3, in: "8.2.0 8.4.0", out: "8.1.9 9.0.0"},
		want{name: "php", version: "8.2.27", via: "config.platform", line: 8, in: "8.2.27", out: "8.2.28"},
	)
}

func TestComposerJSONReadsTheComposerDialect(t *testing.T) {
	assertComponents(t, "composer.json", "\ufeff{\r\n\"require\": {\"php\": \"^7.4|^8.1\"}}",
		want{name: "php", version: "^7.4|^8.1", line: 2, in: "7.4.0 8.1.0", out: "8.0.0"})
}

// "php-64bit" and its siblings are platform packages with PHP's own version,
// and Composer compares package names without case.
func TestComposerJSONVariantsOfThePlatformPackageArePHP(t *testing.T) {
	for _, name := range []string{"php-64bit", "php-ipv6", "php-zts", "php-debug", "PHP"} {
		assertComponents(t, "composer.json", `{"require": {"`+name+`": "8.2.1"}}`,
			want{name: "php", version: "8.2.1", line: 1, in: "8.2.1", out: "8.2.2"})
	}
}

func TestComposerJSONWithoutPHPGivesNothing(t *testing.T) {
	for _, content := range []string{
		`{"require": {"ext-json": "*", "php-di/php-di": "^7"}}`, `{"require": []}`, `{"config": {"platform": {"ext-x": "1"}}}`,
	} {
		assertComponents(t, "composer.json", content)
	}
}

func TestMalformedJSONIsAParseErrorWithALine(t *testing.T) {
	for _, file := range []string{"package.json", "composer.json"} {
		assertParseError(t, file, "{\n  \"engines\": {\n    \"node\": 26.1.0\n  }\n}\n", 3)
		assertParseError(t, file, "", 1)
	}
}
