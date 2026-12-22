// SPDX-License-Identifier: Apache-2.0

package gha

import (
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

const (
	dockerScheme = "docker://"
	unresolved   = "not resolved statically: "
	viaComment   = "version from the comment after the pinned commit"
)

var (
	commitSHA   = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	nodeRuntime = regexp.MustCompile(`^(?i:node)(\d+)$`)
)

// runtimeInputs are the "with" keys that choose the version of a runtime.
var runtimeInputs = []struct{ input, runtime string }{
	{"node-version", "node"},
	{"go-version", "go"},
	{"python-version", "python"},
	{"php-version", "php"},
	{"java-version", "java"},
	{"ruby-version", "ruby"},
	{"dotnet-version", "dotnet"},
	{"bun-version", "bun"},
	{"deno-version", "deno"},
}

func (f *file) uses(n *yaml.Node, s scope) {
	for _, v := range f.values(n, s) {
		image, isImage := cutDockerScheme(v.text)
		switch {
		case isImage:
			f.image(image, v)
		case v.text == "" || strings.HasPrefix(v.text, ".") || strings.HasPrefix(v.text, "$/"):
			// A local action or workflow is scanned as its own file. "$/" is
			// this repository at the commit that runs.
		default:
			f.remoteAction(v, n.LineComment)
		}
	}
}

func cutDockerScheme(text string) (image string, found bool) {
	if len(text) < len(dockerScheme) || !strings.EqualFold(text[:len(dockerScheme)], dockerScheme) {
		return "", false
	}
	return text[len(dockerScheme):], true
}

// remoteAction reports owner/repo[/path]@ref.
func (f *file) remoteAction(v literal, comment string) {
	name, ref, _ := strings.Cut(v.text, "@")
	if strings.Contains(name, model.Unknown) {
		f.note(v, "action name is not static: ")
		return
	}
	spec, via := refVersion(ref), ""
	switch {
	case strings.Contains(ref, model.Unknown):
		ref, spec = "", version.Unknown(unresolved+oneLine(v.raw))
	case commitSHA.MatchString(ref):
		if spec = commentVersion(comment); spec.Known() {
			via = viaComment
		} else {
			spec = version.Unknown("pinned to commit " + ref[:7] + "; version unknown")
		}
	}
	c := model.New(model.KindAction, name, ref, spec)
	c.Via = via
	f.add(c, v)
}

// commentVersion reads "# v4.2.2", "# tag=v4.2.2" and "# pin@v4.2.2".
func commentVersion(comment string) version.Spec {
	text := strings.TrimLeft(comment, "# \t")
	for _, prefix := range []string{"tag=", "pin@"} {
		text = strings.TrimPrefix(text, prefix)
	}
	token, _, _ := strings.Cut(strings.TrimSpace(strings.ReplaceAll(text, "\n", " ")), " ")
	if strings.Contains(token, "://") {
		return version.Unknown("a link is not a version")
	}
	return refVersion(token)
}

// versionSegment tells "login/v0.3.1" from the branch "fix/12-crash".
var versionSegment = regexp.MustCompile(`^(?:[vV][0-9]|[0-9]+\.[0-9])`)

// refVersion reads a git ref. Repositories with several actions put a prefix
// before the version of each: "login/v0.3.1".
func refVersion(ref string) version.Spec {
	spec := version.ParseTag(ref)
	if last := ref[strings.LastIndex(ref, "/")+1:]; !spec.Known() && versionSegment.MatchString(last) {
		if lastSpec := version.ParseTag(last); lastSpec.Known() {
			return lastSpec
		}
	}
	return spec
}

// container reads "container" or one service: an image, or a mapping with one.
func (f *file) container(n *yaml.Node, s scope) {
	if n != nil && n.Kind == yaml.MappingNode {
		n = f.get(n, "image")
	}
	for _, v := range f.values(n, s) {
		// An empty image is valid: the job runs on the host.
		if v.text != "" {
			f.image(v.text, v)
		}
	}
}

func (f *file) image(ref string, v literal) {
	v.raw = model.ClipReference(v.raw)
	c, ok := model.NewImage(ref)
	if !ok {
		f.note(v, "image name is not static: ")
		return
	}
	f.add(c, v)
}

// actionImage reads "runs.image". A Dockerfile is scanned as its own file.
func (f *file) actionImage(n *yaml.Node, s scope) {
	for _, v := range f.values(n, s) {
		if image, isImage := cutDockerScheme(v.text); isImage {
			f.image(image, v)
		}
	}
}

// using reads "runs.using": node24, or composite and docker.
func (f *file) using(n *yaml.Node, s scope) {
	for _, v := range f.values(n, s) {
		if m := nodeRuntime.FindStringSubmatch(v.text); m != nil {
			f.add(model.New(model.KindActionRuntime, "node", m[1], version.ParseSpec(m[1], version.Semver)), v)
		}
	}
}

// with reports the runtime versions among the inputs of a call. The runner
// compares input names without case.
func (f *file) with(n *yaml.Node, s scope) {
	for _, e := range f.pairs(n) {
		for _, known := range runtimeInputs {
			if !strings.EqualFold(e.key.Value, known.input) {
				continue
			}
			for _, v := range f.values(e.value, s) {
				f.runtime(known.runtime, v)
			}
		}
	}
}

func (f *file) runtime(name string, v literal) {
	text, spec := v.text, version.ParseSpec(v.text, version.Semver)
	if strings.Contains(text, model.Unknown) {
		text, spec = "", version.Unknown(unresolved+oneLine(v.raw))
	}
	f.add(model.New(model.KindRuntime, name, text, spec), v)
}
