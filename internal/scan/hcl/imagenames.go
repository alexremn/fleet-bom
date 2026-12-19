// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"regexp"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// imageSetting is an argument or object member that names an image.
type imageSetting struct {
	value  entry
	tag    entry  // the separate tag, without an expr when there is none
	prefix string // "web" in web_image_name
	plain  bool   // image or image_uri: any image reference counts
	notes  bool   // one that cannot be resolved is worth a note
}

var (
	// imageInput are the names module authors give to a container image.
	imageInput = regexp.MustCompile(`^(?:(.+)_)?image(?:_(uri|name|repository|repo))?$`)
	// machineName are prefixes of names that mostly hold a machine image, for
	// which a path alone says nothing: source_image = "debian-cloud/debian-12".
	machineName = regexp.MustCompile(`(?:^|_)(?:os|machine|vm|node|source|boot|disk|ami|instance|server|host)$`)
	// notContainer are values that look like an image reference and are none: an
	// AMI, a Google Cloud image, an Azure URN, a file.
	notContainer = regexp.MustCompile(`^ami-[0-9a-f]{8,17}$|^projects/|(?:^|/)global/images/|` +
		`^(?:debian|ubuntu-os|ubuntu-os-pro|centos|cos|rhel|rhel-sap|rocky-linux|suse|suse-sap|opensuse|windows|windows-sql|fedora-coreos)-cloud/[^/:@]+$|` +
		`^[^/:]+(?::[^/:]+){3}$|(?i:\.(?:png|jpe?g|gif|svg|webp|ico|bmp|iso|img|qcow2|vmdk|vhdx?|ova|raw|tar|t?gz|xz|bz2|zip)$)`)
	runtimeName = regexp.MustCompile(`^(?:node|python|php|go|java|ruby|dotnet)$`)
)

// imageSettingOf returns the image that a setting names. member returns
// another setting of the same block or object.
func (w *imageWalk) imageSettingOf(name string, v entry, member func(string) (entry, bool)) (imageSetting, bool) {
	isURI := name == imageURIKey
	s := imageSetting{value: v, plain: isURI || strings.EqualFold(name, "image"), notes: w.notes || isURI}
	if !w.inputs {
		return s, s.plain
	}
	m := imageInput.FindStringSubmatch(strings.ToLower(name))
	if m == nil {
		return s, false
	}
	s.prefix = m[1]
	s.notes = s.notes || m[2] == "uri" && !machineName.MatchString(s.prefix)
	s.tag, _ = member(strings.TrimPrefix(s.prefix+"_image_tag", "_"))
	return s, true
}

// accepts reports whether a value is meant to be a container image.
func (s imageSetting) accepts(value string) bool {
	value = strings.TrimPrefix(strings.TrimSpace(value), "docker://")
	if notContainer.MatchString(value) {
		return false
	}
	repository, tag := cutTag(value)
	switch {
	case s.plain || tag != "":
		return true
	case machineName.MatchString(s.prefix):
		return false
	case strings.Contains(repository, "/"):
		return true
	}
	c, ok := model.NewImage(value)
	return ok && runtimeName.MatchString(c.Name)
}

// withTag returns the text of an image whose tag is a setting of its own.
func withTag(name, tag text) text {
	separator := ":"
	if strings.HasPrefix(tag.value, "sha256:") {
		separator = "@"
	}
	why := name.why
	if why == "" {
		why = tag.why
	}
	return fromMarked(name.withMarks()+separator+tag.withMarks(), why)
}
