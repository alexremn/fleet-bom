// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/redact"
	"github.com/alexremn/fleet-bom/internal/version"
)

// extraction reads the files of a module with one variable set.
type extraction struct {
	*resolver
	files      []file
	varFile    string // name of the variable set, "" for the automatic one
	source     string // Component.Source of the file being read
	seen       map[componentKey]bool
	written    map[hclsyntax.Expression]bool // images reported at the place they are written
	anywhere   [2]*imageWalk                 // see imagesOf
	modules    *imageWalk                    // the same for the inputs of modules
	providers  map[string]address            // see providerName
	visited    map[nestedVisit]bool          // see nestedVersions
	versions   []clusterValue                // see clusterVersions
	nested     []func()                      // see afterwards
	components []model.Component
	warnings   []model.Warning
	isUserData bool // the block being read holds boot scripts

	isGenerated bool                             // the files are written by Terragrunt
	readAsCode  map[*hclsyntax.TemplateExpr]bool // the texts that they are written from
}

// componentKey is what makes two components the same one.
type componentKey struct {
	kind                                         model.Kind
	file, name, qualified, hidden, version, text string
	line                                         int
}

func keyOf(c model.Component) componentKey {
	return componentKey{c.Kind, c.File, c.Name, c.Qualified, c.Hidden, c.Version, c.Raw, c.Line}
}

// add records a component; via says how its value was derived.
func (x *extraction) add(c model.Component, file string, line int, via string) {
	c.File, c.Line, c.Source, c.Via = file, line, x.source, clean(via)
	if x.isInserted(file) {
		var ok bool
		if c, ok = vetted(c); !ok {
			x.note(hcl.Range{Filename: file, Start: hcl.Pos{Line: line}}, noteInserted)
			return
		}
	}
	key := keyOf(c)
	if x.seen[key] {
		return
	}
	if !x.hasRoom() {
		return
	}
	x.seen[key] = true
	if x.varFile != "" {
		c.Via = strings.TrimSpace(c.Via + " (var-file " + clean(x.varFile) + ")")
	}
	x.components = append(x.components, c)
}

// hasRoom counts what is reported. Beyond the limit the module is not read further.
func (x *extraction) hasRoom() bool {
	if x.outside.room == 0 {
		x.outside.isCrowded = true
		*x.budget = 0
		return false
	}
	x.outside.room--
	return true
}

func (x *extraction) note(rng hcl.Range, message string) {
	if x.isInserted(rng.Filename) && message != noteTemplated && message != noteNotGate {
		message = noteInserted
	}
	if !x.hasRoom() {
		return
	}
	x.warnings = append(x.warnings, model.Warning{
		Code: model.NoteUnresolved, File: rng.Filename, Line: rng.Start.Line, Message: clean(message),
	})
}

// raw returns an expression as written, without the quotes of a string.
func (x *extraction) raw(expr hclsyntax.Expression) string { return clean(x.asWritten(expr)) }

// reference is raw for the reference to an image or a chart.
func (x *extraction) reference(expr hclsyntax.Expression) string {
	s := x.asWritten(expr)
	return clean(redact.Reference(s[:min(len(s), maxRead)]))
}

func (x *extraction) asWritten(expr hclsyntax.Expression) string {
	if x.variableFiles[expr.Range().Filename] { // it can hold a secret
		return "value in a variable file"
	}
	s := x.resolver.source(expr.Range())
	if _, isTemplate := expr.(*hclsyntax.TemplateExpr); isTemplate && len(s) > 2 && s[0] == '"' {
		s = s[1 : len(s)-1]
	}
	return s
}

// via explains a value: what it depends on when part of it is unknown, else
// the references it was resolved through.
func via(expr hclsyntax.Expression, why string) string {
	if why != "" {
		return why
	}
	return references(expr)
}

// settings are the arguments of a resource, a module call or Terragrunt inputs.
type settings map[string]entry

func settingsOf(body *hclsyntax.Body) settings {
	s := settings{}
	for name, attr := range body.Attributes {
		if !isNull(attr.Expr) { // null is the same as absent
			s[name] = entry{expr: attr.Expr}
		}
	}
	return s
}

// all reads every file.
func (x *extraction) all() {
	for _, f := range x.files {
		x.source = sourceOf(f)
		if isStandalone(f) {
			x.generated(f)
		}
		for _, attr := range attributesOf(f.body) {
			if attr.Name == "inputs" && isStandalone(f) {
				x.moduleInputs(f, attr.Expr)
			}
		}
		x.gatesInAttributes(f.body)
		for _, block := range f.body.Blocks {
			x.block(block)
		}
	}
	x.clusterVersions()
}

// affected reads the blocks that the variable set can change.
func (x *extraction) affected(d *dependencies) {
	for _, i := range d.affectedBy(x.changed, x.spend) {
		x.source = sourceOf(d.blocks[i].file)
		x.block(d.blocks[i].block)
	}
	x.clusterVersions()
}

func (x *extraction) block(block *hclsyntax.Block) {
	delete(x.iterators, "each")
	if attr := block.Body.Attributes["for_each"]; attr != nil {
		x.iterators["each"] = iterator{attr.Expr, 2}
	}
	switch {
	case block.Type == "terraform":
		x.requiredProviders(block.Body)
	case block.Type == "provider" && len(block.Labels) == 1:
		if v, ok := settingsOf(block.Body)["version"]; ok {
			x.provider(x.providerName(block.Labels[0], block.LabelRanges[0]), v)
		}
	case block.Type == "resource" && len(block.Labels) > 0:
		x.resource(block)
	case block.Type == "module":
		s := settingsOf(block.Body)
		p := place{source: x.sourceOf(s), name: clipName(strings.Join(block.Labels, " ")), dir: dirOf(block)}
		x.afterwards(func() { x.nestedInArguments(s, p) })
		x.module(s, p)
	case (block.Type == "unit" || block.Type == "stack") && x.source == model.SourceTerragrunt:
		s := settingsOf(block.Body)
		if values, ok := s["values"]; ok {
			name := clipName(strings.Join(block.Labels, " "))
			x.inputs(values.expr, "values", place{source: x.sourceOf(s), name: name, dir: dirOf(block), isNamedByDir: true})
		}
	}
	x.isUserData = block.Type == "data" && len(block.Labels) > 0 && strings.HasSuffix(block.Labels[0], "cloudinit_config")
	x.gatesInBlock(block)
	x.isUserData = false
}

func dirOf(block *hclsyntax.Block) string { return path.Dir(block.TypeRange.Filename) }

func (x *extraction) resource(block *hclsyntax.Block) {
	s, kind := settingsOf(block.Body), block.Labels[0]
	switch kind {
	case "aws_eks_cluster":
		x.eksCluster(block, s)
	case "aws_eks_node_group":
		if v, ok := s["version"]; ok { // without one it follows the cluster
			x.eksReference(v)
		}
	case "aws_db_instance", "aws_rds_cluster", "aws_rds_global_cluster":
		if _, ok := s["engine"]; ok {
			x.database(s, false)
		} else {
			x.note(block.DefRange(), "database engine is not set in this block")
		}
	case "aws_lambda_function":
		x.lambda(s)
	case "aws_ecs_task_definition":
		if v, ok := s[definitionsKey]; ok {
			x.containerDefinitions(v.expr, containers)
		}
	case "helm_release":
		x.chart(s)
	}
	runsContainers := kind == "aws_ecs_task_definition" ||
		strings.HasPrefix(kind, "google_cloud_run_") || strings.HasPrefix(kind, "kubernetes_")
	x.imagesOf(runsContainers).body(block.Body)
}

// module applies the rules for module calls and Terragrunt inputs.
func (x *extraction) module(s settings, p place) {
	x.clusterVersion(s, p)
	if _, ok := s["engine"]; ok {
		x.database(s, true)
	} else if v, ok := s["engine_version"]; ok {
		x.note(v.expr.Range(), "engine_version is set without an engine: what it is the version of is not known")
	}
	x.lambda(s)
	if v, ok := s[definitionsKey]; ok {
		x.containerDefinitions(v.expr, named)
	}
	if v, ok := s["for_each"]; ok { // first, so that each.value is known to be reported
		x.modules.argument("for_each", v, s)
	}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		x.modules.argument(name, s[name], s)
	}
}

// inputs reads the values Terragrunt passes to a module or unit.
func (x *extraction) inputs(values hclsyntax.Expression, what string, p place) {
	x.afterwards(func() { x.nestedVersions(values, p, "") })
	o, why := x.object(values)
	if o != nil {
		why = o.open
	}
	if why != "" {
		x.note(values.Range(), what+" not resolved completely: "+why)
	}
	if o == nil {
		return
	}
	x.module(o.settings(""), p)
}

// moduleInputs reads the top-level inputs of a Terragrunt file. Its module is
// named by the terraform block, or only by the directory when the source is
// inherited.
func (x *extraction) moduleInputs(f file, values hclsyntax.Expression) {
	p := place{dir: path.Dir(f.path), isNamedByDir: true}
	for _, block := range f.body.Blocks {
		if block.Type == "terraform" {
			p.source = x.sourceOf(settingsOf(block.Body))
		}
	}
	x.inputs(values, "inputs", p)
}

// sourceOf returns the module source as far as it is known.
func (x *extraction) sourceOf(s settings) string {
	if source, ok := s["source"]; ok {
		return clipName(x.text(source.expr).value)
	}
	return ""
}

// versionOf evaluates a version; an uncertain one is unknown.
func (x *extraction) versionOf(v entry) text {
	if v.why != "" {
		return text{value: model.Unknown, why: v.why}
	}
	return x.text(v.expr)
}

func (x *extraction) addVersion(c model.Component, v entry, why string) {
	c.Raw = x.raw(v.expr)
	if c.Kind == model.KindChart {
		c.Raw = x.reference(v.expr)
	}
	rng := v.expr.Range()
	x.add(c, rng.Filename, rng.Start.Line, via(v.expr, why))
}

// database reports every engine the block can have with the block's version.
// The version of a module can be set in another file. Without one only an
// engine of RDS counts, because a cache or a search module has an engine too.
func (x *extraction) database(s settings, isModule bool) {
	engine := s["engine"]
	v, hasVersion := s["engine_version"]
	reason := "no engine version set (AWS picks the default)"
	if isModule {
		reason = "engine_version is not set next to the engine; another file or a default can set it"
	}
	for _, name := range x.choices(engine) {
		if isModule && !hasVersion && name.why == "" && !rdsEngine.MatchString(name.value) {
			continue
		}
		if name.why != "" || strings.TrimSpace(name.value) == "" {
			x.note(engine.expr.Range(), "database engine not resolved statically: "+x.raw(engine.expr)+": "+name.why)
			continue
		}
		isShown := !name.isReferenced() || knownEngine.MatchString(name.value)
		if !isShown && !engineName.MatchString(name.value) {
			x.note(engine.expr.Range(), "value of "+references(engine.expr)+" is not a database engine, not shown")
			continue
		}
		platform := func(ver string, spec version.Spec) model.Component {
			c := model.New(model.KindPlatform, clean(name.value), ver, spec)
			if !isShown {
				c = hide(c, name.value, x.raw(engine.expr))
			}
			return c
		}
		if !hasVersion {
			c := platform("", version.Unknown(reason))
			x.addVersion(c, engine, "")
			continue
		}
		t := x.versionOf(v)
		ver, spec := versionFrom(t, version.ParseTag, references(v.expr))
		x.addVersion(platform(ver, spec), v, t.why)
	}
}

// chart reports what a helm_release installs. The chart can be a path or an
// address of which the last part is the name.
func (x *extraction) chart(s settings) {
	chart, ok := s["chart"]
	if !ok {
		return
	}
	t := x.text(chart.expr)
	name, packaged := model.ChartName(t.value)
	if name == "" {
		return // a directory such as "./", whose Chart.yaml has the name
	}
	if strings.Contains(name, unresolved) {
		x.note(chart.expr.Range(), "chart not resolved statically: "+x.reference(chart.expr)+": "+t.why)
		return
	}
	at, ver, spec, why := chart, "", version.Unknown("no version set (Helm takes the latest)"), ""
	if packaged != "" {
		ver, spec = versionFrom(partOf(t, packaged), semver, references(chart.expr))
	} else if v, ok := s["version"]; ok {
		t := x.versionOf(v)
		ver, spec = versionFrom(t, semver, references(v.expr))
		at, why = v, t.why
	}
	c := model.New(model.KindChart, clean(name), ver, spec)
	if t.isReferenced() {
		c = hide(c, c.Name, x.reference(chart.expr))
	}
	x.addVersion(c, at, why)
}

const viaLambda = "lambda runtime"

// lambda reports the language of "runtime"; an unknown identifier such as
// provided.al2023 has none.
func (x *extraction) lambda(s settings) {
	v, ok := s["runtime"]
	if !ok {
		return
	}
	for _, id := range x.choices(v) {
		// With a digit in place of what is unknown, "nodejs${var.v}.x" still
		// names its language.
		name, ver, ok := model.LambdaRuntime(strings.ReplaceAll(id.value, model.Unknown, "0"))
		if !ok {
			if id.why != "" {
				x.note(v.expr.Range(), "lambda runtime not resolved statically: "+x.raw(v.expr)+": "+id.why)
			} else if id.isReferenced() && !strings.HasPrefix(id.value, "provided") {
				x.note(v.expr.Range(), "value of "+references(v.expr)+" is not a known lambda runtime, not shown")
			}
			continue
		}
		how := references(v.expr)
		ver, spec := versionFrom(partOf(id.text, ver), semver, how)
		if id.why != "" {
			ver, spec, how = "", version.Unknown("not resolved statically"), id.why
		} else if !id.sure {
			spec = version.Unknown(reasonChoice)
		}
		c := model.New(model.KindRuntime, name, ver, spec)
		c.Raw = x.raw(v.expr)
		if how != "" {
			how = " (" + how + ")"
		}
		rng := v.expr.Range()
		x.add(c, rng.Filename, rng.Start.Line, viaLambda+how)
	}
}
