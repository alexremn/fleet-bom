// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

func TestVersionFallsBackToTheModuleOfGoInstall(t *testing.T) {
	for _, tc := range []struct{ stamped, module, want string }{
		{"0.1.0", "v0.2.0", "0.1.0"},
		{"dev", "v0.1.0", "0.1.0"},
		{"dev", "(devel)", "dev"},
		{"dev", "", "dev"},
	} {
		if got := versionOf(tc.stamped, tc.module); got != tc.want {
			t.Errorf("versionOf(%q, %q) = %q, want %q", tc.stamped, tc.module, got, tc.want)
		}
	}
}
