// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

const tooMany = "more than 200000 components or notes; the rest of the Dockerfiles of the repository is not read"

func TestFoundHoldsALimitedNumberOfComponents(t *testing.T) {
	found := model.NewFound("Dockerfiles")
	for i := range model.MaxComponents {
		if !found.Add(model.Component{File: "a", Line: i + 1}) {
			t.Fatalf("component %d was refused", i+1)
		}
	}
	if found.IsFull() || len(found.Warnings) != 0 {
		t.Fatalf("full at the limit: %+v", found.Warnings)
	}

	for range 3 {
		if found.Add(model.Component{File: "b"}) {
			t.Error("a component beyond the limit was accepted")
		}
	}

	want := model.Warning{Code: model.WarnTooLarge, File: "b", Message: tooMany}
	if !found.IsFull() || len(found.Components) != model.MaxComponents || len(found.Warnings) != 1 || found.Warnings[0] != want {
		t.Errorf("%d components, warnings %+v", len(found.Components), found.Warnings)
	}
}

func TestFoundHoldsALimitedNumberOfWarnings(t *testing.T) {
	found := model.NewFound("Dockerfiles")

	for range model.MaxComponents + 3 {
		found.Warn(model.Warning{Code: model.NoteUnresolved, File: "a"})
	}

	want := model.Warning{Code: model.WarnTooLarge, File: "a", Message: tooMany}
	if len(found.Warnings) != model.MaxComponents+1 || found.Warnings[model.MaxComponents] != want {
		t.Errorf("%d warnings", len(found.Warnings))
	}
}
