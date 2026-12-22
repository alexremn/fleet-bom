// SPDX-License-Identifier: Apache-2.0

// Package k8s is the extractor for Kubernetes manifests and Helm charts:
// images, feature gates, API versions and charts.
package k8s

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// Extract implements model.Extractor.
func Extract(repo *model.Repo) ([]model.Component, []model.Warning) {
	e := &extractor{repo: repo, charts: map[string]*chart{}, values: map[string]*valuesFile{}}
	for _, file := range repo.Files {
		if e.isFull {
			break
		}
		switch model.Classify(file) {
		case model.FileChart:
			e.chartFile(file)
		case model.FileValues, model.FileYAML:
			e.yamlFile(file)
		}
	}
	return e.components(), e.warnings
}

type extractor struct {
	repo     *model.Repo
	charts   map[string]*chart      // by directory
	values   map[string]*valuesFile // by path
	found    []found
	warnings []model.Warning
	isFull   bool // as much was found as one repository may add to the report
}

// found is a component with what is needed to recognise it as a repetition.
type found struct {
	model.Component
	in        *input
	templated bool // written with a template action, not literally
}

// input is one YAML file.
type input struct {
	path       string
	source     string // model.SourceHelm, SourceKubernetes or SourceYAML
	chart      *chart // the nearest chart above the file, or nil
	isValues   bool
	isStrict   bool // it must be YAML: the scan is incomplete when it is not
	isRendered bool // its template actions were removed
	budget     *budget
}

// yamlFile scans one file that is neither a Chart.yaml nor a workflow.
func (e *extractor) yamlFile(file string) {
	in := &input{path: file, chart: e.chartOf(file)}
	inTemplates := in.chart != nil && strings.HasPrefix(file, path.Join(in.chart.dir, "templates")+"/")
	in.isValues = model.Classify(file) == model.FileValues && !inTemplates
	isPartial := strings.EqualFold(path.Ext(file), ".tpl") // YAML fragments, scripts, anything
	if isPartial && !inTemplates {
		return // a template of something else, such as Terraform's user data
	}
	src, ok := e.read(file)
	if !ok || !in.isValues && !inTemplates && !mentionsKubernetes(src) && !imageKey.MatchString(src) && !mentionsPatch(src) {
		return
	}
	hasManifest := strings.Contains(src, "apiVersion")
	switch {
	case in.isValues || inTemplates:
		in.source = model.SourceHelm
	case hasManifest:
		in.source = model.SourceKubernetes
	case in.chart != nil:
		in.source = model.SourceHelm
	default:
		in.source = model.SourceYAML
	}
	hasActions := strings.Contains(src, "{{")
	isTemplate := isPartial || in.chart != nil && hasActions || templateMark.MatchString(src)
	in.isStrict = in.isValues || !isTemplate
	in.budget = newBudget(0)
	if !in.isValues && hasActions {
		if texts, ok := e.render(in, src); ok {
			in.isRendered = true
			in.isStrict = !isTemplate && !isYAML(src) // else it is only broken without its actions
			for _, t := range texts {
				e.scan(in, t)
			}
			return
		}
	}
	e.scan(in, plainText(src))
}

// templateMark finds what YAML cannot hold at that place, so the file becomes
// YAML only when a tool has filled it in: a value or line that begins with "{{"
// (Go templates, Jinja, Mustache) or has it after a closed string, list or
// mapping, statements of Jinja, ERB and templatefile(), a block that
// templatefile() inserts, the placeholders @NAME@ and %NAME%, and lines of
// [% statement %]. A line of [[ statement ]] could be YAML or bash, so it has to
// begin with a word of Go templates. Elsewhere "{{" is data, such as the format
// of "docker inspect".
var templateMark = regexp.MustCompile(`(?m)(?:^|[:-][ \t]|[\[{,])[ \t]*{{|{%|<%|%{~?[ \t]*(?:if|else|endif|for|endfor)\b|` +
	`^[ \t]*(?:-[ \t]+)*(?:[\w."'/-]+:[ \t]+)?(?:"[^"\n]*"|'[^'\n]*'|[\[{](?:[^"'\n]|"[^"\n]*"|'[^'\n]*')*[\]}])[ \t]*{{|` +
	`^[ \t]*(?:\[%.*%\]|\[\[-?[ \t]*(?:if|else|end|range|with|define|block|template)\b.*\]\])[ \t\r]*$|` +
	`^[ \t]*(?:{#|\${[^}\n]*}[ \t\r]*$)|(?:^|[:-][ \t])[ \t]*(?:@[\w.-]+@|%[\w.-]+%)`)

// isYAML reports whether every document of a file is valid YAML.
func isYAML(src string) bool {
	return !slices.ContainsFunc(plainText(src).chunks(), func(c chunk) bool {
		_, err := parseYAML(c.yaml)
		return err != nil
	})
}

func (e *extractor) read(file string) (src string, ok bool) {
	data, err := e.repo.Read(file)
	if err != nil {
		e.warnings = append(e.warnings, model.ReadWarning(file, err))
		return "", false
	}
	return decode(data), true
}

func (e *extractor) warn(code, file string, line int, message string) {
	if len(e.warnings) >= model.MaxComponents {
		e.full(file)
		return
	}
	e.warnings = append(e.warnings, model.Warning{Code: code, File: file, Line: line, Message: message})
}

// full ends the extraction: the memory for what is found must be bounded.
func (e *extractor) full(file string) {
	if !e.isFull {
		e.isFull = true
		e.warnings = append(e.warnings, model.Warning{
			Code: model.WarnTooLarge, File: file,
			Message: fmt.Sprintf("more than %d components or notes; the rest of the YAML files of the repository is not read", model.MaxComponents),
		})
	}
}

func mentionsKubernetes(src string) bool {
	return strings.Contains(src, "apiVersion") || mentionsGates(src)
}

// imageKey finds a key that can name an image or a chart in any kind of YAML
// file, also in JSON in a string: \"image\":.
var imageKey = regexp.MustCompile(`(?i)(?:image[a-z_]*|repo|repository|repourl|helmcharts)\\?["']?[ \t]*:`)

// mentionsAny reports whether a text can name anything we look for. Most
// partials that are not YAML are messages and scripts.
func mentionsAny(src string) bool {
	lower := strings.ToLower(src)
	return mentionsKubernetes(src) || strings.Contains(lower, "image") || strings.Contains(lower, "repo")
}

func mentionsGates(src string) bool {
	return strings.Contains(src, "eature-gates") || strings.Contains(src, "eature_gates") || strings.Contains(src, "eatureGates")
}

// fact identifies a component within a chart or on a line.
type fact struct {
	scope                    string
	kind                     model.Kind
	name, qualified, version string
}

func (f found) fact(scope string) fact {
	name, qualified := f.Name, f.Qualified
	if known, ok := model.NewImage(f.Hidden); ok {
		name, qualified = known.Name, f.Hidden
	}
	return fact{scope, f.Kind, name, qualified, f.Version}
}

// maxSegments is more than the path of an image has. An image with a longer one
// may be reported twice.
const maxSegments = 10

// components returns what was found without repetitions: a template value that
// only repeats a values file, and an image whose registry is unresolved next
// to the same image with its registry.
func (e *extractor) components() []model.Component {
	known := map[fact]bool{}
	add := func(f fact) {
		known[f] = true
		// What NewImage gives when the registry or more is unresolved.
		for range maxSegments {
			_, rest, hasMore := strings.Cut(f.qualified, "/")
			if !hasMore {
				break
			}
			f.qualified = rest
			known[f] = true
		}
	}
	for _, f := range e.found {
		if f.in.isValues && f.in.chart != nil {
			add(f.fact("chart " + f.in.chart.dir))
		}
		if !f.Partial {
			add(f.fact(f.at()))
		}
	}
	var components []model.Component
	for _, f := range e.found {
		repeatsValues := f.templated && !f.in.isValues && f.in.chart != nil && known[f.fact("chart "+f.in.chart.dir)]
		repeatsLine := f.Partial && known[f.fact(f.at())]
		if !repeatsValues && !repeatsLine {
			components = append(components, f.Component)
		}
	}
	return components
}

func (f found) at() string { return "line " + strconv.Itoa(f.Line) + " " + f.File }
