// SPDX-License-Identifier: Apache-2.0

package scan

import (
	"errors"
	"fmt"
	pathpkg "path"
	"reflect"
	"runtime"

	"github.com/alexremn/fleet-bom/internal/model"
)

// Run executes the extractors on one repository, stamps Repo and Owners on
// every component and Repo on every warning, and returns both sorted.
func Run(repo *model.Repo, extractors []model.Extractor) ([]model.Component, []model.Warning) {
	owners, warnings := repoOwners(repo)
	var comps []model.Component
	for i, extract := range extractors {
		cs, ws := runExtractor(repo, extract, fmt.Sprintf("extractor %d of %d", i+1, len(extractors)))
		comps = append(comps, cs...)
		warnings = append(warnings, ws...)
	}
	ownersOf := map[string][]string{} // a lookup tries every line of the file
	for i := range comps {
		c := &comps[i]
		list, known := ownersOf[c.File]
		if !known {
			list = owners(c.File)
			ownersOf[c.File] = list
		}
		c.Repo, c.Owners = repo.Name, list
		c.Redact() // the one place that all text of files passes on its way to a report
	}
	for i := range warnings {
		warnings[i].Repo = repo.Name
		warnings[i].Redact()
	}
	return model.SortComponents(comps), model.SortWarnings(warnings)
}

// runExtractor turns a panic into a warning: one file that trips a parser must
// not end the program, least of all with Go's exit code 2, which means
// "matches found" here.
func runExtractor(repo *model.Repo, extract model.Extractor, position string) (cs []model.Component, ws []model.Warning) {
	defer func() {
		caught := recover()
		if caught == nil {
			return
		}
		// Only the runtime's own words: another value can hold anything, a path of this machine included.
		reason := "panic"
		var runtimeErr runtime.Error
		if err, ok := caught.(error); ok && errors.As(err, &runtimeErr) {
			reason = runtimeErr.Error()
		}
		name := pathpkg.Base(runtime.FuncForPC(reflect.ValueOf(extract).Pointer()).Name())
		cs, ws = nil, []model.Warning{{
			Code:    model.WarnInternal,
			Message: fmt.Sprintf("%s (%s) failed, its results for this repository are missing: %s", position, name, reason),
		}}
	}()
	return extract(repo)
}
