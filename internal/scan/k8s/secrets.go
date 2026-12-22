// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// A template can come from a pull request and refer to any key of a values
// file that only exists where the scan runs. So a value is put into a template
// only when it cannot be a secret; otherwise it stays unresolved, and no
// component, reason or message can repeat it.

const (
	imageWord = `[a-z]{0,24}\d{0,12}[a-z]{0,24}`
	imagePath = imageWord + `(?:[._-]+` + imageWord + `)*`
)

var (
	// plainVersion is stricter than a tag: "9-x8Kf2" is a tag, or a token.
	plainVersion = regexp.MustCompile(`^v?\d+(?:\.\d+){0,3}(?:[-_+.](?:[a-z]{1,15}[\d.]{0,6}|\d{1,4}(?:\.\d{1,4}){0,3}))*$`)
	apiVersion   = regexp.MustCompile(`^(?:(?:apps|batch|policy|autoscaling|extensions|[a-z0-9.-]+\.k8s\.io)/)?v\d+(?:(?:alpha|beta)\d+)?$`)
	customAPI    = regexp.MustCompile(`^[a-z0-9-]+(?:\.[a-z0-9-]+)+/v\d+(?:(?:alpha|beta)\d+)?$`)
	gateList     = regexp.MustCompile(`^(?:[A-Z][A-Za-z0-9]{0,40}[a-z][A-Za-z0-9]{0,40}=(?:true|false)(?:,\s*|$))+$`)
	// imageKeys say that the value is an image. One that ends in such a word,
	// as "sidecarImage" does and "github" does not, can still be about another
	// thing: "signingKeyForImage".
	imageKeys     = regexp.MustCompile(`^(?:image|image_?(?:[nN]ame|[rR]epo|[rR]epository)|repository|repo|registry)$`)
	imageKeysLike = regexp.MustCompile(`[a-z0-9](?:Image|Repository|Repo|Registry)$`)
	// imageForm has words like "nodejs22" and not like "x8kf2q".
	imageForm = regexp.MustCompile(`^(?:docker://)?` + imagePath + `(?::\d{1,5})?(?:/` + imagePath + `)*(?::([A-Za-z0-9_.-]+))?(?:@sha256:[0-9a-f]{64})?$`)
	kindKey   = regexp.MustCompile(`^(?:kind|.*[a-z0-9]Kind)$`)
	kindName  = regexp.MustCompile(`^(?:[A-Z][a-z]+)+$`)
)

// publicWords are tags and settings that say nothing about a secret.
var publicWords = map[string]bool{
	"true": true, "false": true, "latest": true, "stable": true, "current": true, "lts": true, "edge": true,
	"nightly": true, "main": true, "master": true, "alpine": true, "slim": true,
}

// shows reports whether the value at a key path may be shown.
func (v *valuesFile) shows(keys []string, text string) bool {
	path := strings.Join(keys, ".")
	isShown, seen := v.shown[path]
	if !seen {
		isShown = isPublic(keys[len(keys)-1], text)
		v.shown[path] = isShown
	}
	return isShown
}

// isPublic reports whether the value of a key may be shown. The form of the
// value decides; the key only says which forms are plausible.
func isPublic(key, text string) bool {
	switch {
	case text == "" || publicWords[text] || isVersion(text) || apiVersion.MatchString(text) || gateList.MatchString(text):
		return true
	case key == "apiVersion":
		return customAPI.MatchString(text)
	case kindKey.MatchString(key):
		return kindName.MatchString(text)
	case imageKeys.MatchString(key):
		return isImage(text)
	case imageKeysLike.MatchString(key):
		return isImage(text) && strings.ContainsAny(text, "/.:") // a lone word can be anything
	}
	return false
}

func isImage(text string) bool {
	form := imageForm.FindStringSubmatch(text)
	return form != nil && (form[1] == "" || publicWords[form[1]] || isVersion(form[1]))
}

func isVersion(text string) bool {
	return plainVersion.MatchString(text) && version.ParseTag(text).Known()
}

// hiddenValue is a value that a placeholder in the YAML stands for.
type hiddenValue struct {
	out       int // offset of the placeholder
	key, text string
}

// reveal returns a scalar with its hidden values: as they are, only for
// matching, and as the expressions that stand for them.
func (d *document) reveal(n *yaml.Node) (actual, shown string) {
	if n == nil {
		return "", ""
	}
	parts := strings.Split(n.Value, model.Unknown)
	if len(parts) == 1 || len(d.text.hidden) == 0 || len(n.Value) > maxReference || d.indent+n.Column > maxLine {
		return n.Value, n.Value
	}
	actual, shown = parts[0], parts[0]
	offset := d.text.yamlOffset(d.first+n.Line, d.indent+n.Column)
	for _, part := range parts[1:] {
		text, key := model.Unknown, model.Unknown
		if next := strings.Index(d.text.yaml[offset:], model.Unknown); next >= 0 {
			offset += next
			if value := d.text.hiddenAt(offset); value != nil {
				text, key = value.text, "{{ "+value.key+" }}"
			}
			offset += len(model.Unknown)
		}
		actual += text + part
		shown += key + part
	}
	return actual, shown
}

func (t *text) hiddenAt(out int) *hiddenValue {
	if t.outer != nil {
		return t.outer.hiddenAt(t.originOf(out))
	}
	i := sort.Search(len(t.hidden), func(i int) bool { return t.hidden[i].out >= out })
	if i == len(t.hidden) || t.hidden[i].out != out {
		return nil
	}
	return &t.hidden[i]
}

// expression is a hidden value as reveal shows it.
var expression = regexp.MustCompile(`\{\{ (\.Values\.\S+) \}\}`)

// withhold completes an image with hidden values. c is the image without them,
// or nothing when they are in its name; known is the image with them.
func withhold(c, known model.Component, shown string) model.Component {
	name, tag := splitTag(shown)
	if c.Name != known.Name {
		c = known
		c.Name = model.ClipRaw(name)
		c.Qualified = c.Name
	}
	if c.Name != known.Name || c.Qualified != known.Qualified {
		c.Hidden, c.Partial = known.Qualified, known.Partial
	}
	c.Partial = known.Partial
	if key := expression.FindStringSubmatch(tag); key != nil {
		c.Version, c.Spec = "", version.Unknown("the value of "+model.ClipRaw(key[1])+" is not a version and is not shown")
	} else if key := expression.FindStringSubmatch(name); key != nil && c.Version != "" && c.Version != tag && !publicWords[c.Version] && !isVersion(c.Version) {
		c.Version, c.Spec = "", version.Unknown("the tag in the value of "+model.ClipRaw(key[1])+" is not a version and is not shown")
	}
	return c
}

// splitTag splits a reference into its name and its tag, without the digest.
func splitTag(ref string) (name, tag string) {
	ref, _, _ = strings.Cut(ref, "@")
	last := strings.LastIndex(ref, "/") + 1
	end, tag, _ := strings.Cut(ref[last:], ":")
	return ref[:last] + end, tag
}
