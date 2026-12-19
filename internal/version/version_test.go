// SPDX-License-Identifier: Apache-2.0

package version_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/version"
)

const nodeRange = ">=26.0.0 <26.15.1 || >=27.0.0-0 <27.0.0-alpha.0.4.0"

func constraint(t *testing.T, raw string) version.Constraint {
	t.Helper()
	c, err := version.ParseConstraint(raw)
	if err != nil {
		t.Fatalf("ParseConstraint(%q): %v", raw, err)
	}
	return c
}

// exact returns the Spec of a single version.
func exact(t *testing.T, raw string) version.Spec {
	t.Helper()
	s := version.ParseSpec(raw, version.Semver)
	if !s.Exact() {
		t.Fatalf("ParseSpec(%q) is not exact: %q", raw, s.Reason())
	}
	return s
}

func fields(list string) []string { return strings.Fields(list) }

// assertSelects checks a constraint against versions inside and outside of it.
func assertSelects(t *testing.T, c version.Constraint, in, out string) {
	t.Helper()
	for _, v := range fields(in) {
		if got := version.Match(exact(t, v), c).Outcome; got != version.Confirmed {
			t.Errorf("%q must select %s, got %s", c, v, got)
		}
	}
	for _, v := range fields(out) {
		if got := version.Match(exact(t, v), c).Outcome; got != version.NoMatch {
			t.Errorf("%q must not select %s, got %s", c, v, got)
		}
	}
}

// assertResolves checks which single versions a declaration can resolve to.
func assertResolves(t *testing.T, s version.Spec, in, out string) {
	t.Helper()
	if !s.Known() {
		t.Fatalf("spec is unknown: %s", s.Reason())
	}
	for _, v := range fields(in) {
		if version.Match(s, constraint(t, v)).Outcome == version.NoMatch {
			t.Errorf("must be able to resolve to %s", v)
		}
	}
	for _, v := range fields(out) {
		if got := version.Match(s, constraint(t, v)).Outcome; got != version.NoMatch {
			t.Errorf("must not resolve to %s, got %s", v, got)
		}
	}
}

type setRow struct{ text, in, out string }

// constraintTable is the table "Text / Set / Note" of the design, section 2.1.
// Each row probes both ends of the set.
var constraintTable = []setRow{
	{"26.1.0", "26.1.0", "26.1.0-rc.1 26.1.1-0 26.1.1 26.0.9"},
	{"v26.1.0", "26.1.0", "26.1.0-rc.1 26.1.1-0"},
	{"=26.1.0", "26.1.0", "26.1.0-rc.1 26.1.1-0"},
	{"==26.1.0", "26.1.0", "26.1.0-rc.1 26.1.1-0"},
	{"26.1", "26.1.0 26.1.99", "26.1.0-rc.1 26.2.0-0 26.2.0 26.0.9"},
	{"26.1.x", "26.1.0 26.1.99", "26.1.0-rc.1 26.2.0-0"},
	{"26.1.X", "26.1.0 26.1.99", "26.1.0-rc.1 26.2.0-0"},
	{"26.1.*", "26.1.0 26.1.99", "26.1.0-rc.1 26.2.0-0"},
	{"26", "26.0.0 26.99.0 26.99.1-rc.1", "26.0.0-rc.1 27.0.0-0 27.0.0 25.9.9"},
	{"26.x", "26.0.0 26.99.0", "26.0.0-rc.1 27.0.0-0"},
	{"26.*", "26.0.0 26.99.0", "26.0.0-rc.1 27.0.0-0"},
	{"v26", "26.0.0 26.99.0", "26.0.0-rc.1 27.0.0-0"},
	{"*", "0.0.0-0 0.0.0 1.2.3-rc.1 999.0.0", ""},
	{"x", "0.0.0-0 999.0.0", ""},
	{">=20", "20.0.0 20.0.1 999.0.0", "20.0.0-rc.1 19.9.9"},
	{">20", "21.0.0 999.0.0", "20.0.0 20.99.99 21.0.0-rc.1"},
	{">26.1", "26.2.0 27.0.0", "26.1.0 26.1.99 26.2.0-0"},
	{">26.1.0", "26.1.1-0 26.1.1 27.0.0", "26.1.0 26.1.0-rc.1"},
	{"<27", "26.99.99 0.0.0-0", "27.0.0-0 27.0.0"},
	{"<=26", "26.0.0 26.99.99 1.0.0", "27.0.0-0 27.0.0"},
	{"<=26.1.0", "26.1.0 26.1.0-rc.1", "26.1.1-0 26.1.1"},
	{"<26.15.1", "26.15.0 26.15.1-rc.1 26.15.1-0 1.0.0", "26.15.1 26.15.2"},
	{"^26", "26.0.0 26.99.0", "26.0.0-rc.1 27.0.0-0"},
	{"^26.1", "26.1.0 26.99.0", "26.0.9 26.1.0-rc.1 27.0.0-0"},
	{"^26.1.2", "26.1.2 26.99.0", "26.1.1 26.1.2-rc.1 27.0.0-0"},
	{"^0.2.3", "0.2.3 0.2.99", "0.2.2 0.3.0-0"},
	{"^0.0.3", "0.0.3", "0.0.2 0.0.4-0 0.0.4"},
	{"^0.0", "0.0.0 0.0.9", "0.1.0-0"},
	{"^0", "0.0.0 0.99.0", "1.0.0-0"},
	{"~26.1.2", "26.1.2 26.1.99", "26.1.1 26.2.0-0"},
	{"~26.1", "26.1.0 26.1.99", "26.0.9 26.2.0-0"},
	{"~26", "26.0.0 26.99.0", "25.9.9 27.0.0-0"},
	{"~> 1.31", "1.31.0 1.99.0", "1.30.9 2.0.0-0"},
	{"~=1.31", "1.31.0 1.99.0", "1.30.9 2.0.0-0"},
	{"~> 1.31.2", "1.31.2 1.31.99", "1.31.1 1.32.0-0"},
	{"~=1.31.2", "1.31.2 1.31.99", "1.31.1 1.32.0-0"},
	{"~> 1", "1.0.0 1.99.0", "0.9.9 2.0.0-0"},
	{"!=3.9.*", "3.8.99 3.9.0-rc.1 3.10.0-0 3.10.0", "3.9.0 3.9.99"},
	{"!=3.9.1", "3.9.0 3.9.1-rc.1 3.9.2-0", "3.9.1"},
	{"==3.12.*", "3.12.0 3.12.99", "3.11.9 3.13.0-0"},
	{">=26.0.0 <26.15.1", "26.0.0 26.15.0 26.15.1-rc.1", "25.9.9 26.0.0-rc.1 26.15.1 27.0.0"},
	{">= 26.0.0 < 26.15.1", "26.0.0 26.15.0", "25.9.9 26.15.1"},
	{">=3.11,<3.13", "3.11.0 3.12.99", "3.10.9 3.13.0-0"},
	{">=3.11, <3.13", "3.11.0 3.12.99", "3.10.9 3.13.0-0"},
	{"^8.1 || ^8.2", "8.1.0 8.2.0 8.99.0", "8.0.9 9.0.0-0"},
	{"^7.4||^9", "7.4.0 9.0.0", "8.0.0 10.0.0-0"},
	{">=27.0.0-0", "27.0.0-0 27.0.0-alpha 27.0.0", "26.99.99"},
	{"<27.0.0-alpha.0.4.0", "27.0.0-alpha.0.3.0 26.0.0", "27.0.0-alpha.0.4.0 27.0.0"},
	{"1.0.0-rc", "1.0.0-rc", "1.0.0-rc.0 1.0.0-rc.1 1.0.0-0 1.0.0"},
	{">1.0.0-rc", "1.0.0-rc.0 1.0.0", "1.0.0-rc 1.0.0-beta"},
	{"1.2.3+build.5", "1.2.3", "1.2.4-0"},
}

func TestConstraintSelectsTheDocumentedSet(t *testing.T) {
	for _, row := range constraintTable {
		t.Run(row.text, func(t *testing.T) {
			assertSelects(t, constraint(t, row.text), row.in, row.out)
		})
	}
}

func TestDeclarationResolvesToTheDocumentedSet(t *testing.T) {
	for _, row := range constraintTable {
		if row.text == ">20" || row.text == ">26.1" {
			continue // wider on the declared side, see the next test
		}
		t.Run(row.text, func(t *testing.T) {
			in, out := row.in, row.out
			if !strings.Contains(row.text, "-") {
				in, out = releasesOnly(in), out+" "+prereleasesOnly(in)
			}
			assertResolves(t, version.ParseSpec(row.text, version.Semver), in, out)
		})
	}
}

func releasesOnly(list string) string {
	return strings.Join(slices.DeleteFunc(fields(list), func(v string) bool { return strings.Contains(v, "-") }), " ")
}

func prereleasesOnly(list string) string {
	return strings.Join(slices.DeleteFunc(fields(list), func(v string) bool { return !strings.Contains(v, "-") }), " ")
}

// npm, Composer, Terraform and pip do not pick a prerelease for a range that
// names none. Without this the remedy ">=26.15.1" would stay flagged, because
// the rule also selects the alphas of 27.0.0.
func TestDeclaredRangeThatNamesNoPrereleaseDoesNotResolveToOne(t *testing.T) {
	for raw, want := range map[string]version.Outcome{
		">=26.15.1": version.NoMatch, "^26.15.1": version.NoMatch, ">=26.15.1 || ^24": version.NoMatch,
		">26": version.Possible, "*": version.Possible, ">=20": version.Possible,
		">=26.0.0 <27": version.Possible, "^26.1.0": version.Possible, "26": version.Possible,
		">=26.1.0 <26.3": version.Confirmed,
		">=27":           version.NoMatch, "27": version.NoMatch,
		">=27.0.0-alpha.0": version.Possible, ">=26.15.1 || 27.0.0-alpha.0.3.0": version.Possible,
		">=27.0.0-0 <27.0.0-alpha.0.2.0": version.Confirmed,
		// A single version is what it is.
		"27.0.0-alpha.0.3.0": version.Confirmed, "27.0.0-alpha.0.4.0": version.NoMatch,
	} {
		for _, dialect := range []version.Dialect{version.Semver, version.Composer} {
			if got := version.Match(version.ParseSpec(raw, dialect), constraint(t, nodeRange)).Outcome; got != want {
				t.Errorf("%q: got %s, want %s", raw, got, want)
			}
		}
	}
}

// ">1.2.3 <1.2.4" leaves only the prereleases of 1.2.4, which it does not name.
func TestDeclaredRangeWithoutAnyReleaseIsUnknown(t *testing.T) {
	if s := version.ParseSpec(">1.2.3 <1.2.4", version.Semver); s.Known() || s.Reason() != `unrecognised version ">1.2.3 <1.2.4"` {
		t.Errorf("known=%v reason=%q", s.Known(), s.Reason())
	}
	if !version.ParseSpec(">1.2.3 <1.2.4-rc.1", version.Semver).Known() {
		t.Error("a range that names a prerelease can resolve to one")
	}
}

// PEP 440, Terraform and Composer read ">3.11" as "above 3.11.0" and "!=3.9" as
// "not 3.9.0". Reading them npm's way would report 3.11.5 and 3.9.5 as clean.
func TestDeclaredExclusionOfAPartialVersionExcludesOnlyThatPoint(t *testing.T) {
	for _, dialect := range []version.Dialect{version.Semver, version.Composer} {
		assertResolves(t, version.ParseSpec(">3.11", dialect), "3.11.1 3.11.5 3.12.0", "3.11.0 3.10.9")
		assertResolves(t, version.ParseSpec(">=3.8,!=3.9", dialect), "3.8.0 3.9.5 3.10.0", "3.9.0 3.7.0")
		assertResolves(t, version.ParseSpec(">=3.8,!=3.9.*", dialect), "3.8.0 3.10.0", "3.9.0 3.9.5")
	}
}

func TestComposerDialectDiffersInTildeAndSinglePipe(t *testing.T) {
	assertResolves(t, version.ParseSpec("~8.2", version.Composer), "8.2.0 8.3.0 8.99.0", "8.1.9 9.0.0-0")
	assertResolves(t, version.ParseSpec("~8.2", version.Semver), "8.2.0 8.2.99", "8.1.9 8.3.0-0")
	assertResolves(t, version.ParseSpec("~8.2.3", version.Composer), "8.2.3 8.2.99", "8.2.2 8.3.0-0")
	assertResolves(t, version.ParseSpec("~8", version.Composer), "8.0.0 8.99.0", "7.9.9 9.0.0-0")
	assertResolves(t, version.ParseSpec("^7.4|^8.1", version.Composer), "7.4.0 8.1.0", "8.0.0 9.0.0-0")
	assertResolves(t, version.ParseSpec("^7.4 || ^8.1", version.Composer), "7.4.0 8.1.0", "8.0.0 9.0.0-0")
	if version.ParseSpec("^7.4|^8.1", version.Semver).Known() {
		t.Error("a single | is not an operator of the Semver dialect")
	}
}

func TestOnlyASingleVersionIsExact(t *testing.T) {
	for _, raw := range []string{"26.1.0", "v26.1.0", "=26.1.0", "==26.1.0", "= v26.1.0", "26.1.0-rc.1", "^0.0.3"} {
		if !version.ParseSpec(raw, version.Semver).Exact() {
			t.Errorf("%q must be exact", raw)
		}
	}
	for _, raw := range []string{"26", "26.1", "26.1.x", "*", ">=20", "<27", "^26.1.2", "!=3.9.1", "lts/*", "", "1.0.0 || 2.0.0"} {
		if version.ParseSpec(raw, version.Semver).Exact() {
			t.Errorf("%q must not be exact", raw)
		}
	}
}

func TestPrereleasesFollowSemverPrecedence(t *testing.T) {
	order := fields("1.0.0-0 1.0.0-1 1.0.0-2 1.0.0-10 1.0.0-99999999999999999999999 1.0.0-alpha 1.0.0-alpha.1 " +
		"1.0.0-alpha.beta 1.0.0-beta 1.0.0-beta.2 1.0.0-beta.11 1.0.0-rc.1 1.0.0 1.0.1-0 1.0.1 1.0.2 1.0.10 1.1.0 2.0.0")
	for i, low := range order {
		for j, v := range order {
			want := version.NoMatch
			if j > i {
				want = version.Confirmed
			}
			if got := version.Match(exact(t, v), constraint(t, ">"+low)).Outcome; got != want {
				t.Errorf("%s > %s: got %s, want %s", v, low, got, want)
			}
		}
	}
}

func TestConstraintErrorsNameTheOffendingToken(t *testing.T) {
	for _, tc := range []struct{ raw, token string }{
		{"", "empty"},
		{"   ", "empty"},
		{"=> 1.2", `unexpected "=>"`},
		{">=", `">="`},
		{">=1.2 <", `"<"`},
		{">= >1", `">1"`},
		{"! 1.2", `unexpected "!"`},
		{"latest", `"latest"`},
		{"1.2 - 1.4", `"-"`},
		{"1.2.3.4", `"1.2.3.4"`},
		{"1.2.3rc1", `"1.2.3rc1"`},
		{"1.2 foo", `"foo"`},
		{"26-rc.1", `"26-rc.1"`},
		{"26.x-rc.1", `"26.x-rc.1"`},
		{"1.2.3-", `"1.2.3-"`},
		{"1.2.3-a..b", `"1.2.3-a..b"`},
		{"1.2.3+", `"1.2.3+"`},
		{"1..2", `"1..2"`},
		{"v", `"v"`},
		{"-1", `"-1"`},
		{"^7|^8", `"7|^8"`},
		{"^7 ||", "empty"},
		{"|| ^7", "empty"},
		{"^7 || || ^8", "empty"},
		{">=1,", `unexpected ","`},
		{",>=1", `unexpected ","`},
		{">=1,,<2", `unexpected ","`},
		{"99999999999999999999", `"99999999999999999999"`},
		{"18446744073709551615", `"18446744073709551615"`},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			_, err := version.ParseConstraint(tc.raw)
			if err == nil {
				t.Fatal("want an error")
			}
			if !strings.Contains(err.Error(), tc.token) {
				t.Errorf("error %q does not name %s", err, tc.token)
			}
		})
	}
}

// A rule that can never match would report "clean" for everything.
func TestConstraintThatSelectsNothingIsAnError(t *testing.T) {
	for _, raw := range []string{">=27 <26", "26 24", "!=*", ">*", "<*", ">=27 <26 || ^8", "<0.0.0-0"} {
		if _, err := version.ParseConstraint(raw); err == nil || !strings.Contains(err.Error(), "selects no version") {
			t.Errorf("ParseConstraint(%q): want 'selects no version', got %v", raw, err)
		}
	}
}

func TestConstraintKeepsItsText(t *testing.T) {
	if got := constraint(t, ">= 1.2").String(); got != ">= 1.2" {
		t.Errorf("got %q", got)
	}
	if constraint(t, "*").IsZero() {
		t.Error("a parsed constraint is not the zero constraint")
	}
	if !(version.Constraint{}).IsZero() {
		t.Error("the zero constraint must report IsZero")
	}
}

func TestUnreadableDeclarationIsUnknownWithAReason(t *testing.T) {
	const (
		none       = "no version given"
		unresolved = "not resolved statically"
	)
	alias := func(s string) string { return `"` + s + `" is an alias, not a pinned version` }
	odd := func(s string) string { return `unrecognised version "` + s + `"` }

	rows := map[string]string{
		"": none, "  ": none,
		"\uFFFD": unresolved, "26.\uFFFD": unresolved, "${{ matrix.node }}": unresolved,
		"${NODE}": unresolved, "{{ .Values.x }}": unresolved,
		"3.13.0rc1": odd("3.13.0rc1"), "pypy3.10": odd("pypy3.10"), "1.2 - 1.4": odd("1.2 - 1.4"),
		"1.2.3.4": odd("1.2.3.4"), "ref:main": odd("ref:main"), ">=27 <26": odd(">=27 <26"), "26 24": odd("26 24"),
		"99999999999999999999": odd("99999999999999999999"),
	}
	for _, a := range []string{"latest", "stable", "oldstable", "current", "node", "system", "nightly", "highest",
		"lowest", "lts", "lts/*", "lts/unobtainium", "lts/-1", "LTS/*", "Latest"} {
		rows[a] = alias(a)
	}
	for raw, want := range rows {
		s := version.ParseSpec(raw, version.Semver)
		if s.Known() || s.Exact() || s.Reason() != want {
			t.Errorf("ParseSpec(%q): known=%v reason=%q, want %q", raw, s.Known(), s.Reason(), want)
		}
	}
}

func TestCodenameOfANodeLineIsItsMajorVersion(t *testing.T) {
	for raw, major := range map[string]string{"lts/krypton": "24", "lts/Jod": "22", "lts/iron": "20", "lts/lithium": "26"} {
		assertResolves(t, version.ParseSpec(raw, version.Semver), major+".0.0 "+major+".99.0", major+".0.0-0")
	}
	for raw, major := range map[string]string{"krypton": "24", "krypton-alpine3.25": "24", "lts-krypton": "24", "26-slim": "26"} {
		assertResolves(t, version.ParseNodeTag(raw), major+".0.0 "+major+".99.0", "25.0.0")
	}
	if version.ParseNodeTag("alpine").Known() || version.ParseTag("krypton").Known() {
		t.Error("a variant, and the tag of another image, name no version")
	}
}

func TestDeclarationIsTrimmed(t *testing.T) {
	assertResolves(t, version.ParseSpec(" v26.1.0\r\n", version.Semver), "26.1.0", "26.1.1")
}

func TestKnownDeclarationHasNoReason(t *testing.T) {
	if r := version.ParseSpec("26", version.Semver).Reason(); r != "" {
		t.Errorf("got %q", r)
	}
}

func TestMatchComparesTheTwoSets(t *testing.T) {
	semver := func(raw string) version.Spec { return version.ParseSpec(raw, version.Semver) }
	for _, tc := range []struct {
		name       string
		spec       version.Spec
		constraint string
		outcome    version.Outcome
		reason     string
	}{
		{"exact inside", semver("26.1.0"), nodeRange, version.Confirmed, ""},
		{"exact outside", semver("26.15.1"), nodeRange, version.NoMatch, ""},
		{"floating subset", version.ParseTag("26.3-slim"), nodeRange, version.Confirmed,
			`every version "26.3-slim" can resolve to is selected`},
		{"floating overlap", semver("26"), nodeRange, version.Possible,
			`"26" can resolve to versions inside and outside the selected range`},
		{"fixed minor overlaps", semver("26.15"), nodeRange, version.Possible,
			`"26.15" can resolve to versions inside and outside the selected range`},
		{"open range", semver(">=20"), nodeRange, version.Possible,
			`">=20" can resolve to versions inside and outside the selected range`},
		{"disjoint", semver("24"), nodeRange, version.NoMatch, ""},
		{"next major is not an alpha of it", semver("27"), nodeRange, version.NoMatch, ""},
		{"unknown", semver("lts/*"), nodeRange, version.Possible,
			`version unknown: "lts/*" is an alias, not a pinned version`},
		{"caller's reason", version.Unknown("no tag (defaults to latest)"), nodeRange, version.Possible,
			"version unknown: no tag (defaults to latest)"},
		{"unknown against everything", version.Unknown("x"), "*", version.Possible, "version unknown: x"},
		{"zero spec", version.Spec{}, nodeRange, version.Possible, "version unknown"},
		{"adjacent alternatives cover the whole", semver("26"), "<26.5.0 || >=26.5.0", version.Confirmed,
			`every version "26" can resolve to is selected`},
		{"a hole makes it possible", semver("26"), "!=26.5.0", version.Possible,
			`"26" can resolve to versions inside and outside the selected range`},
		{"union, one part outside", semver("24 || 26.1.0"), nodeRange, version.Possible,
			`"24 || 26.1.0" can resolve to versions inside and outside the selected range`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := version.Match(tc.spec, constraint(t, tc.constraint))
			if got.Outcome != tc.outcome || got.Reason != tc.reason {
				t.Errorf("got %s %q, want %s %q", got.Outcome, got.Reason, tc.outcome, tc.reason)
			}
		})
	}
}

func TestZeroConstraintConfirmsEverything(t *testing.T) {
	for _, s := range []version.Spec{{}, version.Unknown("x"), version.ParseTag("26"), version.ParseTag("26.1.0")} {
		if got := version.Match(s, version.Constraint{}); got != (version.Result{Outcome: version.Confirmed}) {
			t.Errorf("got %+v", got)
		}
	}
}

func TestNodeAdvisoryRangeHasExactEdges(t *testing.T) {
	assertSelects(t, constraint(t, nodeRange),
		"26.0.0 26.1.0 26.15.0 26.15.1-rc.1 27.0.0-alpha.0.3.0 27.0.0-0",
		"24.11.0 25.9.9 26.15.1 26.16.0 27.0.0-alpha.0.4.0 27.0.0 27.1.0")
}

func TestOutcomeNames(t *testing.T) {
	for o, want := range map[version.Outcome]string{
		version.NoMatch: "none", version.Possible: "possible", version.Confirmed: "confirmed",
	} {
		if o.String() != want {
			t.Errorf("got %q, want %q", o, want)
		}
	}
}

func TestLongInputIsUnknownAndShortInMessages(t *testing.T) {
	long := strings.Repeat("!=1.2.3 ", 200_000)
	s := version.ParseSpec(long, version.Semver)
	if s.Known() || len(s.Reason()) > 400 {
		t.Errorf("known=%v, reason of %d bytes", s.Known(), len(s.Reason()))
	}
	if _, err := version.ParseConstraint(long); err == nil || len(err.Error()) > 400 {
		t.Errorf("want a short error, got %v", err)
	}
	if r := version.ParseTag(strings.Repeat("é", 1_000_000)).Reason(); len(r) > 2000 {
		t.Errorf("reason of %d bytes", len(r))
	}
}
