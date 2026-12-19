// SPDX-License-Identifier: Apache-2.0

package version_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/version"
)

func TestFullTagIsExactAndItsVariantIsIgnored(t *testing.T) {
	for tag, want := range map[string]string{
		"26.1.0": "26.1.0", "26.1.0-alpine3.20": "26.1.0", "26.1.0-bookworm-slim": "26.1.0",
		"v26.1.0": "26.1.0", "V26.1.0": "26.1.0", "v4.2.2": "4.2.2",
		"1.31.2-eks-1-31-10": "1.31.2", "20.11.1-r0": "20.11.1", "20.11.1-1nodesource1": "20.11.1",
		"1.2.3.4": "1.2.3", "1.2.3.4.5-x": "1.2.3", "26.1.0_slim": "26.1.0", "1.2.3+k3s1": "1.2.3",
		"1.2.3.Final": "1.2.3", "26.1.0-previewer": "26.1.0", "26.1.0-nextcloud": "26.1.0", " 26.1.0 ": "26.1.0",
		// A prerelease word makes it a prerelease.
		"26.0.0-rc.2-alpine": "26.0.0-rc.2", "1.2.3-rc1": "1.2.3-rc1", "1.2.3-RC1": "1.2.3-RC1",
		"27.0.0-alpha.0.3.0": "27.0.0-alpha.0.3.0", "1.2.3-beta-slim": "1.2.3-beta", "1.2.3-rc.1+b5": "1.2.3-rc.1",
		"1.2.3-devel": "1.2.3", "1.2.3-alpine-dev": "1.2.3", "1.2.3-nightly20250101-slim": "1.2.3-nightly20250101",
		"1.2.3-pre": "1.2.3-pre", "1.2.3-preview.1": "1.2.3-preview.1", "1.2.3-canary.7": "1.2.3-canary.7",
		"1.2.3-next.0": "1.2.3-next.0", "1.2.3-SNAPSHOT": "1.2.3-SNAPSHOT",
	} {
		t.Run(tag, func(t *testing.T) {
			s := version.ParseTag(tag)
			if !s.Exact() {
				t.Fatalf("not exact: known=%v %s", s.Known(), s.Reason())
			}
			if got := version.Match(s, constraint(t, "="+want)).Outcome; got != version.Confirmed {
				t.Errorf("is not %s", want)
			}
		})
	}
}

// "-dev" is a prerelease for some publishers and the variant with a shell for
// others (hardened images), so both ends are possible.
func TestDevTagRunsFromThePrereleaseToTheRelease(t *testing.T) {
	for tag, want := range map[string]version.Outcome{
		"26.0.0-dev": version.Possible, "26.15.1-dev": version.Possible, "26.15.1-DEV": version.Possible,
		"26.15.1-dev-alpine": version.Possible, "26.15.1-dev.3": version.Possible, "26.15.1-dev20250101": version.Possible,
		"26.1.0-dev": version.Confirmed, "v26.1.0-dev": version.Confirmed,
		"26.15.2-dev": version.NoMatch, "24.0.0-dev": version.NoMatch,
	} {
		if got := version.Match(version.ParseTag(tag), constraint(t, nodeRange)).Outcome; got != want {
			t.Errorf("%s: got %s, want %s", tag, got, want)
		}
	}
	s := version.ParseTag("1.2.3-dev")
	assertResolves(t, s, "1.2.3-dev 1.2.3-rc.1 1.2.3", "1.2.3-beta 1.2.4-0 1.2.2")
	if s.Exact() || version.ParseTag("1.2-dev").Known() {
		t.Error("not exact, and unknown on a partial version")
	}
}

func TestPartialTagFloats(t *testing.T) {
	for _, row := range []setRow{
		{"26", "26.0.0 26.99.0", "26.0.0-rc.1 27.0.0-0 25.9.9"},
		{"26-alpine", "26.0.0 26.99.0", "27.0.0-0"},
		{"v4", "4.0.0 4.99.0", "3.9.9 5.0.0-0"},
		{"26.1-slim", "26.1.0 26.1.99", "26.0.9 26.2.0-0"},
		{"8.2-fpm-alpine", "8.2.0 8.2.99", "8.1.9 8.3.0-0"},
		{"8.0.mysql_aurora.3.05.2", "8.0.0 8.0.99", "8.1.0-0"},
		{"15.4", "15.4.0 15.4.9", "15.5.0-0"},
		{"1.x", "1.0.0 1.99.0", "2.0.0-0"},
		{"999", "999.0.0", "1000.0.0"},
	} {
		t.Run(row.text, func(t *testing.T) {
			s := version.ParseTag(row.text)
			if s.Exact() {
				t.Error("must not be exact")
			}
			assertResolves(t, s, row.in, row.out)
		})
	}
}

// An image tag points at whatever was pushed, so no resolver filters it.
func TestTagCanStillResolveToAPrerelease(t *testing.T) {
	if got := version.Match(version.ParseTag("27"), constraint(t, "27.1.0-rc.1")).Outcome; got != version.Possible {
		t.Errorf("got %s", got)
	}
}

func TestTagThatIsNotAVersionIsUnknown(t *testing.T) {
	for _, tag := range []string{
		"latest", "alpine", "lts-alpine", "bookworm", "main", "sha-1a2b3c", "1a2b3c4", "a1b2c3d",
		"11bd71901bbe5b1630ceea73d27597364c9af683", "v", "release-26",
		"26-rc", "26-rc.1", "26.1-beta", "v2-beta", // prerelease word on a partial version
		"3.13.0rc1", "26alpine", "26.1.0~rc1", // glued
		"26-", "26.1.", "26.1.0-", "26 alpine",
		"1.2.99999999999999999999", "1.18446744073709551615",
		// Alpine's _rc and Ruby's .rc name prereleases, in an order this package does not model.
		"26.15.1_rc1-r0", "26.15.1.rc1", "1.2.3.4-rc1",
	} {
		s := version.ParseTag(tag)
		if want := `"` + tag + `" is not a version`; s.Known() || s.Reason() != want {
			t.Errorf("ParseTag(%q): known=%v reason=%q", tag, s.Known(), s.Reason())
		}
	}
}

func TestDateTagDoesNotReadAsACleanVersion(t *testing.T) {
	for _, tag := range []string{
		"20241130", "202412", "1000", "2024", "20241130-alpine", "1234567", "12345678901234567890123",
		"20241130.1", "2024.11.30", "2024.11.30-slim", // build numbers and calendar tags of any length
	} {
		s := version.ParseTag(tag)
		if want := `"` + tag + `" looks like a date or build number`; s.Known() || s.Reason() != want {
			t.Errorf("ParseTag(%q): known=%v reason=%q", tag, s.Known(), s.Reason())
		}
	}
}

func TestTemplatedOrEmptyTagIsUnknown(t *testing.T) {
	for tag, want := range map[string]string{
		"": "no version given", "26-\uFFFD": "not resolved statically", "${TAG}": "not resolved statically",
		"26.{{ x }}": "not resolved statically",
	} {
		if s := version.ParseTag(tag); s.Known() || s.Reason() != want {
			t.Errorf("ParseTag(%q): known=%v reason=%q", tag, s.Known(), s.Reason())
		}
	}
}
