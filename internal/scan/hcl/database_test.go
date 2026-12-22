// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/scan/hcl"
	"github.com/alexremn/fleet-bom/internal/version"
)

// databaseInputs are the two places that set the inputs of a module.
var databaseInputs = map[string]string{
	"main.tf":        "module \"db\" {\n%s\n}",
	"terragrunt.hcl": "inputs = {\n%s\n}",
}

func TestEngineVersionWithoutAnEngineIsANote(t *testing.T) {
	for path, place := range databaseInputs {
		for _, setting := range []string{`engine_version = "13.4"`, "engine_version = var.v", "engine = null\n engine_version = 13"} {
			f := files{path: strings.Replace(place, "%s", setting, 1)}
			line := ":2"
			if strings.Contains(setting, "\n") {
				line = ":3"
			}
			wantComponents(t, f)
			wantWarnings(t, f, "unresolved "+path+line+" ~ engine_version is set without an engine")
		}
	}
}

func TestDatabaseEngineOfAModuleWithoutAVersionHasAnUnknownOne(t *testing.T) {
	constraint, err := version.ParseConstraint("<14")
	if err != nil {
		t.Fatal(err)
	}
	for path, place := range databaseInputs {
		for _, engine := range []string{
			"postgres", "mysql", "mariadb", "aurora", "aurora-mysql", "aurora-postgresql", "oracle-ee", "oracle-se2-cdb",
			"sqlserver-ex", "custom-oracle-ee", "custom-sqlserver-se", "db2-se",
		} {
			f := files{path: strings.Replace(place, "%s", `engine = "`+engine+`"`, 1)}
			c := only(t, f)
			if show(c) != path+":2 platform "+engine+" ?" || !strings.Contains(c.Spec.Reason(), "engine_version is not set next to the engine") {
				t.Errorf("got %s, reason %q", show(c), c.Spec.Reason())
			}
			if got := version.Match(c.Spec, constraint).Outcome; got != version.Possible {
				t.Errorf("%s: matches as %v", engine, got)
			}
			wantWarnings(t, f)
		}
	}
}

func TestOtherEngineOfAModuleWithoutAVersionIsNotReported(t *testing.T) {
	for path, place := range databaseInputs {
		for _, engine := range []string{"redis", "valkey", "memcached", "warp", "OpenSearch", "oracle", "postgres-exporter", ""} {
			f := files{path: strings.Replace(place, "%s", `engine = "`+engine+`"`, 1)}
			wantComponents(t, f)
			wantWarnings(t, f)
		}
	}
}

func TestEngineOfAModuleThatIsNotKnownIsANoteAlsoWithoutAVersion(t *testing.T) {
	f := files{"main.tf": "module \"db\" {\n  engine = var.engine\n}\nmodule \"either\" {\n  engine = var.x ? \"mysql\" : \"redis\"\n}"}
	wantComponents(t, f, "main.tf:5 platform mysql ?")
	wantWarnings(t, f, "unresolved main.tf:2 ~ var.engine has no default")
}

func TestEngineOrVersionAloneDoesNotShowTheValueOfAReference(t *testing.T) {
	for _, setting := range []string{"engine = local.s", "engine = \"custom-${local.s}\"", "engine_version = local.s", "engine_version = \"13-${local.s}\""} {
		for _, secret := range []string{canary, "canary", "custom-canary", "db2-canary"} {
			for path, place := range databaseInputs {
				comps, warnings := hcl.Extract(files{path: strings.Replace(place, "%s", setting, 1) + "\nlocals { s = \"" + secret + "\" }"}.repo())
				if shown := strings.Join(append(lines(comps), lines(warnings)...), "\n"); strings.Contains(strings.ToLower(shown), "canary") {
					t.Errorf("%s: shown in %s", setting, shown)
				}
			}
		}
	}
}
