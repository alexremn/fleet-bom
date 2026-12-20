// SPDX-License-Identifier: Apache-2.0

package model

import (
	"path"
	"regexp"
	"strings"

	"github.com/alexremn/fleet-bom/internal/redact"
)

// packagedChart is the file name that "helm package" gives a chart.
var packagedChart = regexp.MustCompile(`^(.+?)-(v?\d+\.\d+\.\d+(?:[-+].*)?)$`)

// ChartName returns the name of the chart that a name, a path or an address
// stands for, and the version when it is in the name of a package
// ("redis-17.0.0.tgz"). The name is "" when the reference has none ("./").
func ChartName(ref string) (name, ver string) {
	ref, _, _ = strings.Cut(redact.Reference(strings.TrimSpace(ref)), "?")
	name = path.Base(ref)
	if name == "." || name == ".." || name == "/" {
		return "", ""
	}
	file, isPackage := strings.CutSuffix(name, ".tgz")
	if m := packagedChart.FindStringSubmatch(file); isPackage && m != nil {
		return m[1], m[2]
	}
	return file, ""
}
