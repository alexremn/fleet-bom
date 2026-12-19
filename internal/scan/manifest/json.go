// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"slices"
	"strings"
	"unicode"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// phpPackages are the Composer platform packages that carry PHP's own version.
var phpPackages = []string{"php", "php-64bit", "php-ipv6", "php-zts", "php-debug"}

// under reports whether path is key or lies below it. Composer and Poetry
// compare package names without case.
func under(path []string, key ...string) bool {
	return len(path) >= len(key) && slices.EqualFunc(path[:len(key)], key, strings.EqualFold)
}

func packageJSON(data []byte, add adder) error {
	values, err := jsonpos.Scalars(data)
	for _, v := range values {
		switch {
		case under(v.Path, "engines", "node"), under(v.Path, "engines", "[]", "node"):
			add(semver("node", v.Text, v.Line))
		case slices.Equal(v.Path, []string{"engines"}), slices.Equal(v.Path, []string{"engines", "[]"}):
			if ver, isNode := legacyEngine(v.Text); isNode {
				add(semver("node", ver, v.Line))
			}
		}
	}
	return err
}

// legacyEngine reads the old form of engines, a string or a list of strings
// such as "node >=0.10". A range without a name is taken for Node.js.
func legacyEngine(text string) (ver string, isNode bool) {
	ver = strings.TrimLeftFunc(text, unicode.IsLetter)
	name := model.CanonicalName(text[:len(text)-len(ver)])
	return ver, name == "" || name == "v" || name == "node"
}

func composerJSON(data []byte, add adder) error {
	values, err := jsonpos.Scalars(data)
	for _, v := range values {
		for _, name := range phpPackages {
			isPlatform := under(v.Path, "config", "platform", name)
			if !isPlatform && !under(v.Path, "require", name) {
				continue
			}
			c := runtime("php", v.Text, version.ParseSpec(v.Text, version.Composer), v.Line)
			if isPlatform {
				c.Via = "config.platform"
			}
			add(c)
		}
	}
	return err
}
