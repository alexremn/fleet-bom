// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"regexp"

	"github.com/alexremn/fleet-bom/internal/model"
)

// The text of a file that a module inserts can be a secret, and the module can
// come from a pull request. So nothing of it is shown but what has the form of
// an image reference or a feature gate, and messages about it are fixed texts.

const (
	viaInserted  = "inserted by the module"
	noteInserted = "something in this file is not resolved, or is not the image or feature gate it should be; its text is not shown"

	// maxReference is longer than any ordinary image reference.
	maxReference = 300
)

var (
	// imageReference allows for parts that are not resolved.
	imageReference = regexp.MustCompile(`^(?:docker://)?(?:[a-z0-9.\-` + unresolved + `]+(?::[0-9` + unresolved + `]+)?/)?` +
		`[a-z0-9` + unresolved + `][a-z0-9._/\-` + unresolved + `]*(?::[A-Za-z0-9_.\-` + unresolved + `]{1,128})?` +
		`(?:@(?:sha256:[0-9a-f]{64}|` + unresolved + `))?$`)
	// gateName is CamelCase, as every Kubernetes feature gate.
	gateName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*[a-z][A-Za-z0-9]*$`)
)

const maxGateName = 80

func (r *resolver) isInserted(file string) bool { return r.outside.names[file] }

// vetted returns a component found in an inserted file as it may be shown.
func vetted(c model.Component) (model.Component, bool) {
	switch c.Kind {
	case model.KindImage: // checked by newImage
		if c.Via != "" {
			c.Via = viaInserted
		}
		return c, true
	case model.KindFeatureGate:
		name := cmp.Or(c.Hidden, c.Name)
		return c, len(name) <= maxGateName && gateName.MatchString(name)
	}
	return c, false
}
