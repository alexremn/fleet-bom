// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/catalog"
)

func TestCatalogListShowsTheSourceOfEveryRule(t *testing.T) {
	custom := writeFile(t, filepath.Join(t.TempDir(), "acme.yaml"), rule("ACME-BUSYBOX", "busybox", "low"))

	human := invoke(t, "catalog", "list", "--catalog", custom)
	asJSON := invoke(t, "catalog", "list", "--catalog", custom, "-o", "json")

	wantCode(t, human, exitClean)
	wantText(t, "stdout", human.stdout, "ACME-BUSYBOX", custom, "NODE-26-JSON-PARSE", "embedded")
	if want := "\nThe built-in rules state the facts as of " + catalog.AsOf + ".\n"; !strings.HasSuffix(human.stdout, want) {
		t.Errorf("stdout does not end with %q:\n%s", want, human.stdout)
	}
	var list struct {
		AsOf  string `json:"built_in_as_of"`
		Rules []struct{ ID, Source string }
	}
	if err := json.Unmarshal([]byte(asJSON.stdout), &list); err != nil {
		t.Fatal(err)
	}
	if list.AsOf != catalog.AsOf {
		t.Errorf("built_in_as_of = %q", list.AsOf)
	}
	if len(list.Rules) != 6 || list.Rules[0].ID != "ACME-BUSYBOX" || list.Rules[0].Source != custom {
		t.Errorf("rules = %v", list.Rules)
	}
	wantUsageError(t, invoke(t, "catalog", "list", "-o", "csv"), "csv")
}

func TestCatalogValidate(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, filepath.Join(dir, "good.yaml"), rule("ACME-A", "busybox", "low"))
	same := writeFile(t, filepath.Join(dir, "same.yaml"), rule("ACME-A", "redis", "low"))
	bad := writeFile(t, filepath.Join(dir, "bad.yaml"), rule("ACME-B", "busybox", "urgent"))

	t.Run("a valid file is ok", func(t *testing.T) {
		res := invoke(t, "catalog", "validate", good)
		wantCode(t, res, exitClean)
		if want := "ok: " + good + " (1 rule)\n"; res.stdout != want {
			t.Errorf("stdout = %q, want %q", res.stdout, want)
		}
	})
	t.Run("a bad file is an error that names file, rule and field", func(t *testing.T) {
		wantUsageError(t, invoke(t, "catalog", "validate", bad), bad, "ACME-B", "severity")
	})
	t.Run("a bad file does not hide the good one", func(t *testing.T) {
		res := invoke(t, "catalog", "validate", bad, good)
		wantCode(t, res, exitError)
		wantText(t, "stdout", res.stdout, "ok: "+good)
		wantText(t, "stderr", res.stderr, bad)
	})
	t.Run("an ID used in two paths is an error, as in a scan", func(t *testing.T) {
		res := invoke(t, "catalog", "validate", good, same)
		wantCode(t, res, exitError)
		wantText(t, "stderr", res.stderr, "ACME-A", "already used")
	})
	t.Run("a path is required", func(t *testing.T) {
		wantUsageError(t, invoke(t, "catalog", "validate"), "arg")
	})
}
