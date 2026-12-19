// SPDX-License-Identifier: Apache-2.0

package scan_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan"
)

// readTree has a file in every place an ignore rule can reach. The value is
// whether the rules of TestReadAppliesTheRulesOfTheWalk leave it readable.
var readTree = map[string]bool{
	"userdata.sh": true, "app.yaml": true, "svc/userdata.sh": true, "svc/in/app.yaml": true, "svc/vendor": true,
	// .gitignore, at the root and deeper
	"out/a.sh": false, "out/deep/er/app.yaml": false, "x.gen.sh": false, "svc/x.gen.sh": false, "svc/keep.gen.sh": true,
	"svc/local.sh": false, "local.sh": true, "allow/a.sh": false, "allow/sub/a.sh": false, "allow/sub/a.yaml": true,
	// .fleet-bom-ignore, which also brings one back, and --ignore-file
	"own/a.sh": false, "own/deep/app.yaml": false, "forced.gen.sh": true, "extra/a.sh": false, "a/extra/app.yaml": false,
	// never entered
	"vendor/a.sh": false, "svc/node_modules/x/a.sh": false, ".terraform/modules/x/main.tf": false, ".git/config": false,
	// owners are read whatever the patterns say
	"CODEOWNERS": true, "docs/CODEOWNERS": true, "docs/a.sh": false, ".github/CODEOWNERS": true, scan.IgnoreFile: true,
}

func TestReadAppliesTheRulesOfTheWalk(t *testing.T) {
	files := map[string]string{}
	for path := range readTree {
		files[path] = "x"
	}
	files[".gitignore"] = "/out/\n*.gen.sh\n"
	files["svc/.gitignore"] = "!keep.gen.sh\n/local.sh\n"
	files["allow/.gitignore"] = "*\n!*/\n!*.yaml\n"
	files[scan.IgnoreFile] = "/own/\n!/forced.gen.sh\ndocs/\n"
	opts := scan.Options{ExtraIgnore: []byte("extra/\nCODEOWNERS\n/.github/\n")}
	repo := discover(t, opts, tree(t, files))[0]

	for path, readable := range readTree {
		_, err := repo.Read(path)
		if readable && err != nil {
			t.Errorf("Read(%q): %v", path, err)
		}
		if !readable && !errors.Is(err, model.ErrIgnored) {
			t.Errorf("Read(%q) error = %v, want ErrIgnored", path, err)
		}
	}
	for _, path := range repo.Files {
		if _, err := repo.Read(path); err != nil {
			t.Errorf("a file of the walk cannot be read: %q: %v", path, err)
		}
	}
}

func TestReadCannotBeTalkedIntoADirectoryThatIsNeverEntered(t *testing.T) {
	root := tree(t, map[string]string{".git/config": "token", "svc/vendor/a.sh": "", "own/a.sh": "", scan.IgnoreFile: "/own/\n", "app.yaml": ""})
	repo := discover(t, scan.Options{}, root)[0]
	for _, path := range []string{
		".git/config", ".GIT/config", ".Git/CONFIG", "./.git/config", "svc/../.git/config", "svc/.././/.gIt/config", "svc/Vendor/a.sh",
		"svc/../own/a.sh", ".git/missing",
	} {
		if data, err := repo.Read(path); !errors.Is(err, model.ErrIgnored) {
			t.Errorf("Read(%q) = %q, %v; want ErrIgnored", path, data, err)
		}
	}
}

func TestReadTakesOnlyTheNamesThatADirectoryLists(t *testing.T) {
	// Where a file system ignores case or Unicode form, other spellings would pass the ignore rules.
	root := tree(t, map[string]string{".git/HEAD": "", ".gitignore": "/secret\u00e9/\n", "secret\u00e9/a.sh": "", "svc/a.sh": ""})
	repo := discover(t, scan.Options{}, root)[0]
	for _, path := range []string{"SECRET\u00e9/a.sh", "secrete\u0301/a.sh", "svc/A.sh", "missing.sh", "svc", "", "/etc/passwd", "../fleet/svc/a.sh"} {
		if data, err := repo.Read(path); err == nil || errors.Is(err, model.ErrIgnored) {
			t.Errorf("Read(%q) = %q, %v; want another error", path, data, err)
		}
	}
}

func TestReadFollowsNoSymbolicLink(t *testing.T) {
	root := tree(t, map[string]string{
		".git/config": "token", ".gitignore": "/secrets/\n", "secrets/prod.env": "token", "svc/a.sh": "", "app.yaml": "",
	})
	for link, target := range map[string]string{
		"config.sh": ".git/config", "dir": ".git", "env.sh": "secrets/prod.env", "svc/up": "..", "chain.sh": "config.sh", "plain.sh": "svc/a.sh",
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	repos, _, err := scan.Discover([]string{root}, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"config.sh", "dir/config", "env.sh", "svc/up/secrets/prod.env", "chain.sh", "plain.sh"} {
		data, err := repos[0].Read(path)
		if err == nil || errors.Is(err, model.ErrIgnored) || err.Error() != "symbolic link not followed" {
			t.Errorf("Read(%q) = %q, %v", path, data, err)
		}
	}
}

func TestReadStaysOutOfANestedRepository(t *testing.T) {
	// its own .gitignore decides what is secret there
	root := tree(t, map[string]string{".git/HEAD": "", "lib/.git": "", "lib/.gitignore": "/a.sh\n", "lib/a.sh": "token"})
	if data, err := discover(t, scan.Options{}, root)[0].Read("lib/a.sh"); err == nil || errors.Is(err, model.ErrIgnored) {
		t.Errorf("Read = %q, %v", data, err)
	}
}
