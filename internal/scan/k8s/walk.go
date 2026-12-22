// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// place is where a node stands in its document.
type place struct {
	keys  []string // keys that lead to it; "[]" for a list item
	depth int
	data  bool // below the data of a ConfigMap or Secret: file content, not images
}

func (p place) below(key string) place {
	return place{append(slices.Clip(p.keys), key), p.depth + 1, p.data}
}

// key returns the key the node is the value of.
func (p place) key() string {
	if len(p.keys) == 0 {
		return ""
	}
	return p.keys[len(p.keys)-1]
}

// visit walks a node and everything below it.
func (d *document) visit(n *yaml.Node, p place) {
	if !d.spend(p.depth) {
		return
	}
	switch n.Kind {
	case yaml.MappingNode:
		d.visitMapping(n, p)
	case yaml.SequenceNode:
		if isPatchKey(p.key()) {
			n = d.withoutPatches(n, p)
		}
		for _, item := range n.Content {
			d.budget.text(follow(item))
		}
		if d.isSpent() {
			d.exceeded = true
			return
		}
		if d.gates {
			d.gateArguments(n)
		}
		for _, item := range n.Content {
			// Scalar items are arguments and were read as such.
			if item = follow(item); item.Kind != yaml.ScalarNode {
				d.visit(item, p.below("[]"))
			} else if d.spend(p.depth) {
				d.embeddedImages(item, p)
			}
		}
	case yaml.ScalarNode:
		if d.patch(n, p) {
			return
		}
		if d.gates {
			d.gateText(n)
		}
		d.embeddedImages(n, p)
	}
}

func (d *document) visitMapping(n *yaml.Node, p place) {
	f := d.fieldsOf(n, p.depth)
	if d.isSpent() {
		d.exceeded = true
		return
	}
	if p.depth > 0 && f.first("metadata") != nil {
		d.apiOf(f) // a manifest inside another object, not a reference to one
	}
	if !p.data {
		d.images(n, f, p)
		d.installedChart(f, p)
	}
	if d.gates {
		d.gateArgumentPair(f)
	}
	isConfig, isOperation := isConfigKind(f.text("kind")), d.operation(f, p)
	for key, value := range pairs(n) {
		below := p.below(key.Value)
		if isConfig && isDataKey(key.Value) {
			below.data = true
		}
		if isOperation && (key.Value == "value" || key.Value == "<<") {
			continue
		}
		if d.gates && isGateKey(key.Value) {
			d.gateValue(value, below)
			continue
		}
		d.visit(value, below)
	}
}

func isConfigKind(kind string) bool { return kind == "ConfigMap" || kind == "Secret" }

func isDataKey(key string) bool {
	return key == "data" || key == "stringData" || key == "binaryData"
}

// apis reports apiVersion and kind of a document, and of the items of a List.
func (d *document) apis(n *yaml.Node, depth int) {
	if !d.spend(depth) {
		return
	}
	d.visits += len(n.Content) / 2
	f := d.fieldsOf(n, depth)
	d.apiOf(f)
	if !slices.ContainsFunc(f.scalars("kind"), func(kind *yaml.Node) bool { return strings.HasSuffix(kind.Value, "List") }) {
		return
	}
	for _, items := range f["items"] {
		if items.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range items.Content {
			d.apis(follow(item), depth+1)
		}
	}
}

// apiOf reports the apiVersion and kind of one manifest.
func (d *document) apiOf(f fields) {
	for _, pair := range d.product(f.scalars("apiVersion"), f.scalars("kind")) {
		raw, templated := d.written(pair[0])
		kind, _ := d.written(pair[1])
		d.api(pair[0].Value, pair[1].Value, raw, kind, d.offset(pair[0]), templated)
		if strings.HasPrefix(pair[0].Value, "eksctl.io/") && pair[1].Value == "ClusterConfig" {
			d.eksctlCluster(f.first("metadata"))
		}
	}
}

// eksctlCluster reports the Kubernetes version of a cluster that eksctl makes.
func (d *document) eksctlCluster(metadata *yaml.Node) {
	if metadata == nil {
		return
	}
	ver := d.fieldsOf(metadata, 1).firstText("version")
	if ver == nil {
		d.report(model.New(model.KindPlatform, "eks", "", version.Unknown("no version set (eksctl picks the default)")), metadata, false)
		return
	}
	raw, templated := d.written(ver)
	value := substitution.ReplaceAllString(ver.Value[:min(len(ver.Value), maxReference)], model.Unknown)
	c := model.New(model.KindPlatform, "eks", value, version.ParseSpec(value, version.Semver))
	c.Raw = model.ClipRaw(raw)
	d.report(c, ver, templated)
}

var apiName = regexp.MustCompile(`^[A-Za-z0-9./-]+$`)

// api reports one apiVersion and kind pair found at an offset of the source;
// raw and rawKind are how they are written.
func (d *document) api(apiVersion, kind, raw, rawKind string, offset int, templated bool) {
	name := apiVersion + "/" + kind
	if apiName.MatchString(name) {
		c := model.New(model.KindAPI, name, "", version.Spec{})
		c.Raw = model.ClipRaw(raw)
		d.reportAt(c, offset, templated)
		return
	}
	if isPlaceholder(name) {
		d.note(offset, "apiVersion of "+model.ClipRaw(rawKind)+" is templated: "+model.ClipRaw(raw))
	}
}
