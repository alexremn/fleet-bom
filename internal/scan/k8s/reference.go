// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/redact"
)

// reference is an image reference in parts.
type reference struct{ registry, repository, tag, digest string }

func (r reference) String() string {
	ref := strings.TrimSpace(r.repository)
	if registry := strings.Trim(r.registry, " /"); registry != "" {
		ref = registry + "/" + ref
	}
	if r.tag != "" {
		ref += ":" + strings.TrimSpace(r.tag)
	}
	if r.digest != "" {
		ref += "@" + strings.TrimPrefix(r.digest, "@")
	}
	return ref
}

// maxReference is longer than any image reference, placeholders included.
const maxReference = 1024

// substitution is a part of a value that another tool fills in: envsubst and
// Flux, make and Azure Pipelines, a variable without braces as in GitLab CI, and
// any template language with "{{".
var substitution = regexp.MustCompile(`\$\{[^}]*\}|\$\([^)]*\)|\$[A-Za-z_]\w*|\{\{.*?\}\}`)

func isPlaceholder(s string) bool {
	return strings.Contains(s, model.Unknown) || strings.Contains(s, "{{") || strings.Contains(s, "$")
}

// newImage parses a reference; raw is how it is written. A name that is not
// static becomes a note at n.
func (d *document) newImage(ref, raw string, n *yaml.Node) (model.Component, bool) {
	return d.newHiddenImage(ref, ref, ref, raw, n)
}

// newHiddenImage is newImage for a reference with hidden values: actual has
// them, shown has their expressions.
func (d *document) newHiddenImage(ref, actual, shown, raw string, n *yaml.Node) (model.Component, bool) {
	if len(ref) > maxReference {
		return model.Component{}, false
	}
	raw, shown = model.ClipReference(raw), redact.Reference(shown)
	static := substitution.ReplaceAllString(ref, model.Unknown)
	if isSomethingElse(static) {
		return model.Component{}, false
	}
	c, ok := model.NewImage(static)
	if actual != ref {
		actual = substitution.ReplaceAllString(actual, model.Unknown)
		if known, valid := model.NewImage(actual); valid && !isSomethingElse(actual) {
			c, ok = withhold(c, known, shown), true
		}
	}
	if ok {
		c.Raw = raw
		return c, true
	}
	if isPlaceholder(ref) {
		problem := "image name is not static: "
		if d.text.isRendered() {
			problem = "image name is templated: "
		}
		d.note(d.offset(n), problem+raw)
	}
	return c, false
}

// fileName matches the names of pictures, pages and repositories of code.
var fileName = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|svg|webp|avif|ico|bmp|tiff?|iso|img|qcow2|vmdk|vhdx?|ova|pdf|html?|css|json|ya?ml|md|txt|git)$`)

// isSomethingElse reports whether the value of an image key is prose, an
// address or a file. Other tools than Kubernetes use the same keys for them.
func isSomethingElse(ref string) bool {
	ref = strings.TrimSpace(ref)
	_, digest, _ := strings.Cut(ref, "@")
	return strings.ContainsAny(ref, " \t\r\n") ||
		strings.Contains(strings.TrimPrefix(ref, "docker://"), "://") ||
		strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, ".") ||
		strings.Contains(digest, "/") || // git@github.com:acme/web
		fileName.MatchString(ref)
}

// slug is the name of a repository on GitHub, or an image on Docker Hub.
var slug = regexp.MustCompile(`^[^/.:$]+/[^/]+$`)

// hasTag reports whether a reference already names its version.
func hasTag(ref string) bool {
	if len(ref) > maxReference {
		return false
	}
	ref = substitution.ReplaceAllString(ref, model.Unknown)
	return strings.ContainsAny(ref[strings.LastIndex(ref, "/")+1:], ":@")
}
