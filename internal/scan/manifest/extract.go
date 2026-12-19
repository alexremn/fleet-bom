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

// adder takes one component and reports whether it wants more.
type adder func(model.Component) bool

// parsers read one file each, without a byte order mark. The error is a
// *jsonpos.SyntaxError; components found before it are added all the same.
var parsers = map[string]func([]byte, adder) error{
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
	found := model.NewFound("runtime manifests")
	for _, file := range repo.Files {
		if found.IsFull() {
			break
		}
		if model.Classify(file) != model.FileManifest {
			continue
		}
		data, err := repo.Read(file)
		if err != nil {
			found.Warn(model.ReadWarning(file, err))
			continue
		}
		err = parsers[path.Base(file)](bytes.TrimPrefix(data, []byte("\ufeff")), func(c model.Component) bool {
			c.Source, c.File = model.SourceManifest, file
			return found.Add(c)
		})
		if err != nil {
			warning := model.Warning{Code: model.WarnParse, File: file, Message: err.Error()}
			var syntax *jsonpos.SyntaxError
			if errors.As(err, &syntax) {
				warning.Line = syntax.Line
			}
			found.Warn(warning)
		}
	}
	return found.Components, found.Warnings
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
