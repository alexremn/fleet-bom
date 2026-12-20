// SPDX-License-Identifier: Apache-2.0

package dockerfile

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// plainName is a path whose last segment is complete: "-node" is not.
var plainName = regexp.MustCompile(`^(?:.*/)?[A-Za-z0-9]+(?:[._-]+[A-Za-z0-9]+)*$`)

// image records the image an instruction names, unless it is one of the first
// stages of the file.
func (f *file) image(ref, instruction string, line, stages int) {
	x := f.expand(f.lex, ref, f.vars)
	if x.text == "scratch" || f.isStage(x.text, stages) || f.isStage(x.named, stages) {
		return
	}
	c, ok := resolve(x)
	if !ok {
		message := "image " + strconv.Quote(model.ClipReference(ref)) + " of " + instruction + " is not resolved"
		if via := x.via(); via != "" {
			message += ": " + via
		}
		f.warn(model.NoteUnresolved, line, message)
		return
	}
	f.add(c, model.ClipReference(ref), x.via(), line)
}

// resolve parses the reference with the unknown parts marked. An unknown prefix
// ("${PREFIX}node:26") is taken for a registry and leaves the name known; an
// unknown part after that ("node${NAME}:26") does not.
func resolve(x expansion) (model.Component, bool) {
	ref := x.text
	if strings.HasPrefix(ref, "/") { // "${REGISTRY}/node" with an empty default
		ref = model.Unknown + ref
	}
	if c, ok := model.NewImage(ref); ok {
		return c, true
	}
	name, version := cutName(x.named)
	last := strings.LastIndex(name, "/") + 1
	name = name[:last] + strings.TrimLeft(name[last:], model.Unknown)
	if !plainName.MatchString(name) {
		return model.Component{}, false
	}
	if _, marked := cutName(x.text); marked != "" {
		version = marked
	}
	return model.NewImage(name + version)
}

// cutName splits a reference before its tag or digest.
func cutName(ref string) (name, version string) {
	last := strings.LastIndex(ref, "/") + 1
	if i := strings.IndexAny(ref[last:], ":@"); i >= 0 {
		return ref[:last+i], ref[last+i:]
	}
	return ref, ""
}

// isStage reports whether ref is the name or the index of one of the first
// stages. "base-${TARGETARCH}" is one when it can be.
func (f *file) isStage(ref string, stages int) bool {
	if n, err := strconv.Atoi(ref); err == nil {
		return n >= 0 && n < stages
	}
	ref = strings.ToLower(ref)
	if !strings.Contains(ref, model.Unknown) {
		n, found := f.index[ref]
		return ref != "" && found && n < stages
	}
	glob := strings.ReplaceAll(ref, model.Unknown, "*")
	if strings.Trim(glob, "*") == "" {
		return false
	}
	for _, name := range f.stages[:stages] {
		if !f.spend((len(glob) + 1) * (len(name) + 1)) {
			return false
		}
		if matched, err := path.Match(glob, name); err == nil && matched {
			return true
		}
	}
	return false
}
