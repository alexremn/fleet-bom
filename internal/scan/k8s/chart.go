// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"path"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/redact"
	"github.com/alexremn/fleet-bom/internal/version"
)

// chart is what templates and values files need to know about their chart.
type chart struct {
	dir        string
	meta       *valuesFile // Chart.yaml
	values     string      // path of its values.yaml
	appVersion string
}

// valuesFile is a parsed values file. ok is false when it cannot be parsed;
// a file that does not exist has no values, which is fine. Many look-ups go
// to the same mappings, so each is read once.
type valuesFile struct {
	root     *yaml.Node
	ok       bool
	budget   *budget
	mappings map[*yaml.Node]fields
	shown    map[string]bool // what isPublic found, by key path
}

func (v *valuesFile) fieldsOf(n *yaml.Node) fields {
	f, seen := v.mappings[n]
	if !seen {
		f = v.budget.fieldsOf(n, 0)
		v.mappings[n] = f
	}
	return f
}

// at returns the value at a path of keys. known is false when the file cannot
// be read or the path leads through something that is not a mapping.
func (v *valuesFile) at(keys []string) (value *yaml.Node, known bool) {
	if !v.ok {
		return nil, false
	}
	value = v.root
	for _, key := range keys {
		if value == nil || value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
			return nil, true
		}
		if value.Kind != yaml.MappingNode {
			return nil, false
		}
		value = v.fieldsOf(value).first(key)
		if v.budget.isSpent() {
			return nil, false
		}
	}
	return value, true
}

// chartOf returns the chart a file belongs to: the nearest directory above it
// that has a Chart.yaml.
func (e *extractor) chartOf(file string) *chart {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if c, seen := e.charts[dir]; seen {
			return c
		}
		if chartFile := path.Join(dir, "Chart.yaml"); e.repo.Has(chartFile) {
			c := &chart{dir: dir, meta: e.parseFile(chartFile), values: path.Join(dir, "values.yaml")}
			c.appVersion = c.meta.fieldsOf(c.meta.root).text("appVersion")
			e.charts[dir] = c
			return c
		}
		if dir == "." || dir == "/" {
			return nil
		}
	}
}

// valuesOf returns the content of a values file; templates and overrides look
// values up in it. Problems are reported when the file itself is scanned.
func (e *extractor) valuesOf(file string) *valuesFile {
	parsed, seen := e.values[file]
	if !seen {
		parsed = e.parseFile(file)
		e.values[file] = parsed
	}
	return parsed
}

// parseFile reads the first document of a YAML file.
func (e *extractor) parseFile(file string) *valuesFile {
	v := &valuesFile{budget: newBudget(0), mappings: map[*yaml.Node]fields{}, shown: map[string]bool{}}
	if !e.repo.Has(file) {
		v.ok = true
		return v
	}
	data, err := e.repo.Read(file)
	if err != nil {
		return v
	}
	src := decode(data)
	v.budget.limit += len(src)
	chunks := plainText(src).chunks()
	if len(chunks) == 0 {
		v.ok = true
		return v
	}
	v.root, err = parseYAML(chunks[0].yaml)
	v.ok = err == nil
	return v
}

// chartFile reports the chart of a Chart.yaml and its dependencies.
func (e *extractor) chartFile(file string) {
	src, ok := e.read(file)
	if !ok {
		return
	}
	t := plainText(src)
	chunks := t.chunks()
	if len(chunks) == 0 {
		return
	}
	in := &input{path: file, source: model.SourceHelm, chart: e.chartOf(file), budget: newBudget(len(src))}
	d := e.document(in, t, chunks[0])
	root, err := parseYAML(chunks[0].yaml)
	if err != nil {
		d.warnParse(model.WarnParse, chunks[0], err, "")
		return
	}
	f := d.fieldsOf(root, 0)
	d.chartComponent(f.firstText("name"), f.firstText("version"), "")
	if dependencies := f.first("dependencies"); dependencies != nil && dependencies.Kind == yaml.SequenceNode {
		for _, dependency := range dependencies.Content {
			f := d.fieldsOf(follow(dependency), 0)
			d.chartComponent(f.firstText("name"), f.firstText("version"), f.text("repository"))
		}
	}
}

// installedChart reports a chart that a mapping of Argo CD, Flux or Kustomize
// installs.
func (d *document) installedChart(f fields, p place) {
	parent := ""
	if len(p.keys) > 1 {
		parent = p.keys[len(p.keys)-2]
	}
	switch {
	case f.text("chart") != "" && f.text("repoURL") != "": // a source of an Application
		d.chartComponent(f.firstText("chart"), f.firstText("targetRevision"), f.text("repoURL"))
	case parent == "chart" && p.key() == "spec": // of a HelmRelease
		d.chartComponent(f.firstText("chart"), f.firstText("version"), "")
	case parent == "helmCharts" && p.key() == "[]":
		d.chartComponent(f.firstText("name"), f.firstText("version"), f.text("repo"))
	}
}

// chartComponent reports a chart, at its version when it has one. The name can
// be a path: "./charts/web", or "charts/web" in an OCI registry.
func (d *document) chartComponent(name, ver *yaml.Node, repository string) {
	if name == nil || len(name.Value) > maxReference {
		return
	}
	static := substitution.ReplaceAllString(name.Value, model.Unknown)
	base, packaged := model.ChartName(static)
	if base == "" {
		return // a directory such as "./", whose Chart.yaml has the name
	}
	if strings.Contains(base, model.Unknown) {
		raw, _ := d.written(name)
		d.note(d.offset(name), "chart name is not static: "+model.ClipReference(raw))
		return
	}
	at, value := name, ""
	if packaged != "" {
		value, ver = packaged, name
	} else if ver != nil {
		at = ver
		value = substitution.ReplaceAllString(ver.Value[:min(len(ver.Value), maxReference)], model.Unknown)
	}
	raw, templated := d.written(at)
	spec := version.ParseSpec(value, version.Semver)
	if strings.Contains(value, model.Unknown) {
		value = ""
	}
	c := model.New(model.KindChart, base, value, spec)
	switch {
	case repository != "":
		c.Raw = model.ClipRaw(redact.Repository(repository))
	case ver != nil:
		c.Raw = model.ClipReference(raw)
	}
	d.report(c, at, templated)
}
