// SPDX-License-Identifier: Apache-2.0

package version

import "strings"

// nodeLines are the release lines of Node.js by codename
// (github.com/nodejs/Release, schedule.json).
var nodeLines = map[string]string{
	"argon": "4", "boron": "6", "carbon": "8", "dubnium": "10", "erbium": "12", "fermium": "14",
	"gallium": "16", "hydrogen": "18", "iron": "20", "jod": "22", "krypton": "24", "lithium": "26",
}

// ParseNodeTag is ParseTag for an image of Node.js, whose tags can name a
// release line: "krypton-alpine", "lts-krypton".
func ParseNodeTag(raw string) Spec {
	name := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "lts-")
	if major, ok := nodeLines[firstSegment(name)]; ok {
		return ParseTag(major)
	}
	return ParseTag(raw)
}

// nodeLine returns the major version that "lts/krypton" stands for.
func nodeLine(text string) (major string, ok bool) {
	name, isLTS := strings.CutPrefix(strings.ToLower(text), "lts/")
	major, isLine := nodeLines[name]
	return major, isLTS && isLine
}
