// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"errors"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/alexremn/fleet-bom/internal/jsonpos"
	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// goMod reports the minimum Go version: the toolchain line, else the go line.
func goMod(data []byte) ([]model.Component, error) {
	file, err := modfile.Parse("go.mod", data, nil)
	if err != nil {
		// Parse rejects directives newer than itself. ParseLax skips them, and
		// the toolchain line too: the go line is then a lower minimum.
		file, err = modfile.ParseLax("go.mod", data, nil)
	}
	if err != nil {
		return nil, goModError(err)
	}
	if t := file.Toolchain; t != nil && t.Name != "default" {
		return minimumGo(strings.TrimPrefix(t.Name, "go"), "toolchain", t.Syntax), nil
	}
	if file.Go != nil {
		return minimumGo(file.Go.Version, "go", file.Go.Syntax), nil
	}
	return []model.Component{runtime("go", "", version.Unknown("no go directive"), 1)}, nil
}

func minimumGo(ver, directive string, at *modfile.Line) []model.Component {
	c := runtime("go", ver, version.ParseSpec(">="+ver, version.Semver), at.Start.Line)
	c.Via = directive + " directive (minimum)"
	return []model.Component{c}
}

// goModError keeps the first error of the list and its line.
func goModError(err error) error {
	var list modfile.ErrorList
	if errors.As(err, &list) && len(list) > 0 {
		return &jsonpos.SyntaxError{Line: list[0].Pos.Line, Message: list[0].Err.Error()}
	}
	return err
}
