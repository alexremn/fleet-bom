// SPDX-License-Identifier: Apache-2.0

// Package manifest extracts language runtimes from package.json, go.mod,
// pyproject.toml, composer.json and the version files of version managers.
package manifest

import (
	"bytes"
	"errors"
	"path"
	"strings"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// parsers read one file each, without a byte order mark. The error is a
// *jsonpos.SyntaxError; components found before it are returned with it.
var parsers = map[string]func([]byte) ([]model.Component, error){
	".nvmrc":          nodeVersion,
	".node-version":   nodeVersion,
	".python-version": pythonVersion,
	".tool-versions":  toolVersions,
	"package.json":    packageJSON,
	"composer.json":   composerJSON,
	"go.mod":          goMod,
	"pyproject.toml":  pyproject,
}

// Extract implements model.Extractor.
func Extract(repo *model.Repo) ([]model.Component, []model.Warning) {
	var comps []model.Component
	var warnings []model.Warning
	for _, file := range repo.Files {
		if model.Classify(file) != model.FileManifest {
			continue
		}
		data, err := repo.Read(file)
		if err != nil {
			warnings = append(warnings, model.ReadWarning(file, err))
			continue
		}
		found, err := parsers[path.Base(file)](bytes.TrimPrefix(data, []byte("\ufeff")))
		if err != nil {
			warning := model.Warning{Code: model.WarnParse, File: file, Message: err.Error()}
			var syntax *jsonpos.SyntaxError
			if errors.As(err, &syntax) {
				warning.Line = syntax.Line
			}
			warnings = append(warnings, warning)
		}
		for _, c := range found {
			c.Source, c.File = model.SourceManifest, file
			comps = append(comps, c)
		}
	}
	return comps, warnings
}

func runtime(name, ver string, spec version.Spec, line int) model.Component {
	c := model.New(model.KindRuntime, name, strings.TrimSpace(ver), spec)
	c.Line = line
	return c
}

// semver is a runtime whose version is written in the Semver dialect.
func semver(name, ver string, line int) model.Component {
	return runtime(name, ver, version.ParseSpec(ver, version.Semver), line)
}
