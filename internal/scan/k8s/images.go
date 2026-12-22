// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/redact"
	"github.com/alexremn/fleet-bom/internal/version"
)

const (
	viaAppVersion = "empty tag: Chart.yaml appVersion"
	viaValues     = "repository from values.yaml"
)

// repositoryKeys name an image without its tag, next to imageTag or the like.
var repositoryKeys = []string{"imageName", "imageRepository", "imageRepo", "image_name", "image_repository", "image_repo"}

// images reports the images a mapping names by itself, in any of the shapes
//
//	image: repository:tag                       sidecarImage: repository:tag
//	{registry, repository, tag, digest}         {registry, image, tag, digest}
//	image: {name, tag}                          image: {reference}
//	{repo, tag}                                 images: [{name, newName, newTag, digest}]
//	{imageName, imageTag}                       {image_name, image_tag}, and repo or repository for name
//	{tag} in a values file that overrides another one
func (d *document) images(n *yaml.Node, f fields, p place) {
	repositories := f.scalars("repository")
	names := f.scalars("image")
	tags := slices.Concat(f.scalars("tag"), f.scalars("imageTag"), f.scalars("image_tag"))

	var untagged []*yaml.Node // images whose tag is a key of its own
	for _, name := range names {
		if len(tags) > 0 && !hasTag(name.Value) {
			untagged = append(untagged, name)
		} else if name.Tag == "!!str" || !strings.HasPrefix(name.Tag, "!!") {
			d.image(name)
		}
	}
	for key, value := range pairs(n) {
		namesImage := strings.HasSuffix(strings.ToLower(key.Value), "image") ||
			slices.ContainsFunc(repositoryKeys, func(name string) bool { return strings.EqualFold(name, key.Value) })
		if key.Value != "image" && namesImage && hasText(value) {
			if actual, _ := d.reveal(value); hasTag(actual) {
				d.image(value)
			}
		}
	}

	if len(p.keys) > 1 && p.key() == "[]" && p.keys[len(p.keys)-2] == "images" {
		d.kustomizedImage(f)
	}
	if p.key() == "kustomize" {
		d.argoImages(f.first("images"))
	}

	ofImage := strings.HasSuffix(strings.ToLower(p.key()), "image")
	hasTagKey := len(f["tag"])+len(f["imageTag"])+len(f["image_tag"]) > 0
	if hasTagKey {
		repositories = append(repositories, f.scalars("repo")...)
		for _, key := range repositoryKeys {
			repositories = append(repositories, slices.DeleteFunc(f.scalars(key),
				func(name *yaml.Node) bool { return hasTag(name.Value) })...) // a whole reference was read above
		}
	}
	if ofImage && len(repositories)+len(names) == 0 {
		repositories = append(f.scalars("name"), f.scalars("reference")...)
	}
	d.composedImages(f, untagged, tags)
	if len(f["tag"])+len(tags) == 0 {
		tags = f.scalars("version")
	}
	if d.in.source == model.SourceYAML && !ofImage && !hasTagKey && len(tags)+len(f["registry"])+len(f["digest"]) == 0 && !d.loose {
		repositories = slices.DeleteFunc(repositories, isSlug)
	}
	d.composedImages(f, repositories, tags)
	if len(repositories)+len(names) == 0 && !d.loose {
		d.overriddenTag(f, tags, p, ofImage)
	}
}

// isSlug reports whether a repository without a tag is more likely to be one
// of code than one of images.
func isSlug(repository *yaml.Node) bool { return slug.MatchString(repository.Value) }

// kustomizedImage reads an entry of the images of a kustomization.
func (d *document) kustomizedImage(f fields) {
	pin := cmp.Or(f.firstText("newTag"), f.firstText("digest"))
	at := cmp.Or(pin, f.firstText("newName"))
	if at == nil {
		return // the entry changes nothing
	}
	name := cmp.Or(f.text("newName"), f.text("name"))
	if name == "" && f.text("newTag") != "" { // set by an operation of a patch
		d.note(d.offset(at), "image tag without a repository")
		return
	}
	ref := reference{repository: name, tag: f.text("newTag"), digest: f.text("digest")}.String()
	raw, templated := d.written(at)
	if !d.text.isRendered() {
		raw = ref
	}
	if c, ok := d.newImage(ref, raw, at); ok {
		if pin == nil && !c.Spec.Known() {
			c.Spec = version.Unknown("newName only: the tag stays the one set where the image is used")
		}
		d.report(c, at, templated)
	}
}

// argoImages reads the images of an Argo CD source: "[name=]newName[:newTag]".
// As in "kustomize edit set image", "*" keeps what the kustomization has.
func (d *document) argoImages(images *yaml.Node) {
	if images == nil || images.Kind != yaml.SequenceNode {
		return
	}
	for _, item := range images.Content {
		item = follow(item)
		if !hasText(item) || !d.spend(0) {
			continue
		}
		current, ref, isRenamed := strings.Cut(item.Value, "=")
		if !isRenamed {
			current, ref = model.Unknown, item.Value
		}
		part := func(value string) []*yaml.Node {
			if value == "*" {
				return nil
			}
			n := *item
			n.Value = value
			return []*yaml.Node{&n}
		}
		ref = redact.Reference(ref)
		name, tag := splitTag(ref)
		_, digest, _ := strings.Cut(ref, "@")
		d.kustomizedImage(fields{"name": part(current), "newName": part(name), "newTag": part(tag), "digest": part(digest)})
	}
}

// image reports a scalar that is a whole reference.
func (d *document) image(n *yaml.Node) {
	raw, templated := d.written(n)
	actual, shown := d.reveal(n)
	if c, ok := d.newHiddenImage(n.Value, actual, shown, raw, n); ok {
		d.report(c, n, templated)
	}
}

// composedImages reports repositories whose tag is a key of its own.
func (d *document) composedImages(f fields, repositories, tags []*yaml.Node) {
	if len(tags) == 0 {
		tags = []*yaml.Node{nil}
	}
	registry, digest := f.text("registry"), f.text("digest")
	realRegistry, shownRegistry := d.reveal(f.firstText("registry"))
	for _, pair := range d.product(repositories, tags) {
		repository, tag := pair[0], pair[1]
		parts := reference{registry: registry, repository: repository.Value, digest: digest}
		written := parts
		at, templated := repository, false
		written.repository, templated = d.written(repository)
		if tag != nil {
			var isTagTemplated bool
			parts.tag = tag.Value
			written.tag, isTagTemplated = d.written(tag)
			at, templated = tag, templated || isTagTemplated
		} else if empty := f.first("tag"); empty != nil {
			at = empty
		}

		realRepository, shownRepository := d.reveal(repository)
		realTag, shownTag := d.reveal(tag)
		actual := reference{realRegistry, realRepository, realTag, digest}
		shown := reference{shownRegistry, shownRepository, shownTag, digest}
		c, ok := d.newHiddenImage(parts.String(), actual.String(), shown.String(), written.String(), at)
		if !ok {
			continue
		}
		if tag == nil && parts.digest == "" && !hasTag(parts.repository) {
			c = d.withoutTag(c, f.hasEmpty("tag") || f.hasEmpty("imageTag") || f.hasEmpty("image_tag"))
		}
		d.report(c, at, templated)
	}
}

// languageRuntimes are images an application runs on. Their version is never
// the version of the application.
var languageRuntimes = map[string]bool{
	"node": true, "bun": true, "deno": true, "python": true, "php": true, "ruby": true, "perl": true,
	"go": true, "rust": true, "erlang": true, "elixir": true, "dotnet": true, "aspnet": true,
	"java": true, "jdk": true, "jre": true, "openjdk": true, "eclipse-temurin": true, "amazoncorretto": true,
}

// withoutTag completes an image of a values file that has no tag. An empty tag
// means the appVersion of the chart, which is the convention of "helm create"
// for the chart's own values; a missing one means nothing.
func (d *document) withoutTag(c model.Component, isEmpty bool) model.Component {
	if d.loose || !d.in.isValues || c.Spec.Known() {
		return c
	}
	isOwnValues := d.in.chart != nil && d.in.path == d.in.chart.values
	if isEmpty && isOwnValues && d.in.chart.appVersion != "" && !languageRuntimes[c.Name] {
		c.Version, c.Spec, c.Via = model.ClipRaw(d.in.chart.appVersion), version.ParseTag(d.in.chart.appVersion), viaAppVersion
		return c
	}
	c.Spec = version.Unknown("no tag in " + path.Base(d.in.path))
	return c
}

// overriddenTag reads a mapping that has a tag and no repository: in a values
// file the repository is at the same keys of the values.yaml it overrides.
func (d *document) overriddenTag(f fields, tags []*yaml.Node, p place, ofImage bool) {
	if len(tags) == 0 {
		tags = f.scalars("digest")
	}
	if len(tags) == 0 {
		return
	}
	base := d.overridden(p)
	repository := base.part(p, append([]string{"repository", "repo", "image"}, repositoryKeys...)...)
	if hasTag(repository.actual) {
		return // a complete reference does not take a tag from elsewhere
	}
	registry, digest := base.part(p, "registry"), f.text("digest")
	if own := f.text("registry"); own != "" {
		registry = part{own, own, own}
	}
	for _, tag := range tags {
		if repository.actual == "" {
			if ofImage {
				d.note(d.offset(tag), "image tag without a repository")
			}
			continue
		}
		ownTag := tag.Value
		if ownTag == digest {
			ownTag = ""
		}
		ref := reference{registry.text, repository.text, ownTag, digest}.String()
		actual := reference{registry.actual, repository.actual, ownTag, digest}.String()
		shown := reference{registry.shown, repository.shown, ownTag, digest}.String()
		if c, ok := d.newHiddenImage(ref, actual, shown, shown, tag); ok {
			c.Via = viaValues
			d.report(c, tag, false)
		}
	}
}

// part is a part of a reference that another file holds: with a placeholder
// when it must not be shown, as it is, and with an expression for it.
type part struct{ text, actual, shown string }

// part returns the first of some keys of the mapping at a place that has text.
func (f fields) part(p place, keys ...string) part {
	for _, key := range keys {
		text := f.text(key)
		switch {
		case text == "":
			continue
		case isPublic(key, text):
			return part{text, text, text}
		}
		return part{model.Unknown, text, "{{ .Values." + strings.Join(append(slices.Clone(p.keys), key), ".") + " }}"}
	}
	return part{}
}

// overridden returns the mapping that a place of this values file overrides:
// in the values.yaml next to it, else in the one of its chart.
func (d *document) overridden(p place) fields {
	if !d.in.isValues {
		return nil
	}
	base := path.Join(path.Dir(d.in.path), "values.yaml")
	if !d.repo.Has(base) && d.in.chart != nil {
		base = d.in.chart.values
	}
	if base == d.in.path {
		return nil
	}
	values := d.valuesOf(base)
	value, _ := values.at(p.keys)
	return values.fieldsOf(value)
}

// embeddedImage finds a line of embedded YAML that names an image.
var embeddedImage = regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]+)*(?:image|repository):[ \t]+([^\s#].*)$`)

// embeddedImages mentions the images in a text that holds YAML, such as the Helm
// values of an Argo CD application. It is not read further.
func (d *document) embeddedImages(n *yaml.Node, p place) {
	if p.data || d.searched[n] || !strings.Contains(n.Value, "\n") {
		return
	}
	d.searched[n] = true
	line, counted := 0, 0
	for _, span := range embeddedImage.FindAllStringSubmatchIndex(n.Value, -1) {
		line += strings.Count(n.Value[counted:span[0]], "\n")
		counted = span[0]
		value, _, _ := strings.Cut(n.Value[span[2]:span[3]], " #")
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		isMapping := strings.HasPrefix(value, "{") && !strings.HasPrefix(value, "{{")
		if isMapping || !isSomethingElse(substitution.ReplaceAllString(value, model.Unknown)) {
			content := strings.TrimSpace(n.Value[span[0]:span[1]])
			offset := d.contentOffset(n, line)
			d.note(offset, "image in embedded text is not read: "+model.ClipReference(d.text.quote(offset, content)))
		}
	}
}
