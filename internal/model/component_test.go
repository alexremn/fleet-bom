// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

func TestCanonicalNameMapsAliasesToTheRuntime(t *testing.T) {
	for in, want := range map[string]string{
		"nodejs": "node", "node.js": "node", "node": "node", "NodeJS": "node",
		"golang": "go", "go": "go", "python3": "python", "python": "python",
		"php-fpm": "php", "php-cli": "php", "php-apache": "php", "php": "php",
		"Ruby": "ruby", "calico-node": "calico-node", "": "",
	} {
		if got := model.CanonicalName(in); got != want {
			t.Errorf("CanonicalName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLambdaRuntimeIdentifiers(t *testing.T) {
	for id, want := range map[string][2]string{
		"nodejs26.x": {"node", "26"}, "nodejs20.x": {"node", "20"}, "nodejs4.3": {"node", "4.3"},
		"nodejs4.3-edge": {"node", "4.3"}, "python3.12": {"python", "3.12"}, "java21": {"java", "21"},
		"java8.al2": {"java", "8"}, "dotnet8": {"dotnet", "8"}, "dotnetcore3.1": {"dotnet", "3.1"},
		"go1.x": {"go", "1"}, "ruby3.3": {"ruby", "3.3"},
	} {
		name, ver, ok := model.LambdaRuntime(id)
		if !ok || name != want[0] || ver != want[1] {
			t.Errorf("LambdaRuntime(%q) = %q %q %v", id, name, ver, ok)
		}
	}
	for _, id := range []string{"provided.al2023", "provided", "", "nodejs", "26.x", "rust1.x", model.Unknown, "nodejs" + model.Unknown} {
		if _, _, ok := model.LambdaRuntime(id); ok {
			t.Errorf("LambdaRuntime(%q) must not be known", id)
		}
	}
}

func TestNewNormalisesTheNameByKind(t *testing.T) {
	spec := version.ParseTag("26")
	for _, tc := range []struct {
		kind     model.Kind
		in, want string
	}{
		{model.KindRuntime, "NodeJS", "node"},
		{model.KindAction, "Actions/Checkout", "actions/checkout"},
		{model.KindPlatform, "EKS", "eks"},
		{model.KindChart, "nodejs", "nodejs"},
		{model.KindAPI, "policy/v1beta1/PodDisruptionBudget", "policy/v1beta1/PodDisruptionBudget"},
		{model.KindFeatureGate, "NodeSwap", "NodeSwap"},
	} {
		c := model.New(tc.kind, tc.in, "26", spec)
		if c.Kind != tc.kind || c.Name != tc.want || c.Version != "26" || c.Raw != "26" || !c.Spec.Known() {
			t.Errorf("New(%s, %q) = %+v", tc.kind, tc.in, c)
		}
	}
}

func TestPlaceholderNeverStaysInAVersion(t *testing.T) {
	c := model.New(model.KindPlatform, "eks", "1."+model.Unknown, version.ParseSpec("1."+model.Unknown, version.Semver))
	if c.Version != "1.?" || c.Raw != "1.?" || c.Spec.Known() {
		t.Errorf("got %+v", c)
	}
}

func TestNewGateShowsTheValueAndHasNoVersion(t *testing.T) {
	c := model.NewGate("NodeSwap", "true")
	if c.Kind != model.KindFeatureGate || c.Name != "NodeSwap" || c.Raw != "NodeSwap=true" || c.Version != "" {
		t.Errorf("got %+v", c)
	}
	if got := version.Match(c.Spec, version.Constraint{}).Outcome; got != version.Confirmed {
		t.Errorf("a gate rule without a version must confirm, got %s", got)
	}
	if c := model.NewGate("NodeSwap", ""); c.Raw != "NodeSwap" {
		t.Errorf("Raw = %q", c.Raw)
	}
}

func TestOnlyNotesLeaveTheScanComplete(t *testing.T) {
	for _, code := range []string{model.WarnParse, model.WarnRead, model.WarnTooLarge, model.WarnFetch, model.WarnTruncated, model.WarnInternal} {
		w := model.Warning{Code: code}
		if !w.Incomplete() || (model.Report{Warnings: []model.Warning{w}}).Complete() {
			t.Errorf("%s must make the scan incomplete", code)
		}
	}
	notes := []model.Warning{{Code: model.NoteUnresolved}, {Code: model.NoteFallback}, {Code: model.NoteSymlink}, {Code: model.NoteNested}, {Code: model.NoteEmpty}}
	if slices.ContainsFunc(notes, model.Warning.Incomplete) || !(model.Report{Warnings: notes}).Complete() {
		t.Error("notes must not make the scan incomplete")
	}
	if !(model.Report{}).Complete() {
		t.Error("no warning means complete")
	}
}

func TestClipRawMakesSourceTextFitForOutput(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "node:26": "node:26", "a" + model.Unknown + "b": "a?b",
		strings.Repeat("x", 200):                  strings.Repeat("x", 200),
		strings.Repeat("x", 201):                  strings.Repeat("x", 200),
		strings.Repeat("x", 199) + "é":            strings.Repeat("x", 199),
		strings.Repeat(model.Unknown, 1_000_000):  strings.Repeat("?", 200),
		strings.Repeat(model.Unknown, 199) + "éx": strings.Repeat("?", 199),
		strings.Repeat("\x80", 300):               "", // not text; must not panic
	} {
		if got := model.ClipRaw(in); got != want {
			t.Errorf("ClipRaw(%.20q...) = %q (%d bytes), want %d bytes", in, got, len(got), len(want))
		}
	}
}

func TestReadWarningTellsTooLargeFromUnreadable(t *testing.T) {
	w := model.ReadWarning("a/big.yaml", fmt.Errorf("a/big.yaml: %w", model.ErrTooLarge))
	if w.Code != model.WarnTooLarge || w.File != "a/big.yaml" || w.Message != "file is larger than 10 MiB" {
		t.Errorf("got %+v", w)
	}
	w = model.ReadWarning("x.tf", &fs.PathError{Op: "open", Path: "/home/me/x.tf", Err: fs.ErrPermission})
	if w.Code != model.WarnRead || strings.Contains(w.Message, "/home") || !strings.Contains(w.Message, "permission denied") {
		t.Errorf("got %+v", w)
	}
	if w = model.ReadWarning("x.tf", errors.New("boom")); !strings.Contains(w.Message, "boom") {
		t.Errorf("got %+v", w)
	}
}

func TestRepoLookups(t *testing.T) {
	r := &model.Repo{Files: []string{
		"Dockerfile", "chart/Chart.yaml", "chart/templates/a.yaml", "chart/templates/sub/c.yaml",
		"chart/values.yaml", "chart-b/values.yaml", "go.mod",
	}}
	slices.Sort(r.Files) // by contract

	if !r.Has("chart/values.yaml") || r.Has("chart") || r.Has("chart/nope.yaml") {
		t.Error("Has is wrong")
	}
	for dir, want := range map[string][]string{
		"":                 {"Dockerfile", "go.mod"},
		".":                {"Dockerfile", "go.mod"},
		"chart":            {"chart/Chart.yaml", "chart/values.yaml"},
		"chart/":           {"chart/Chart.yaml", "chart/values.yaml"},
		"chart/templates":  {"chart/templates/a.yaml"},
		"chart/templates/": {"chart/templates/a.yaml"},
		"nope":             nil,
	} {
		if got := r.InDir(dir); !reflect.DeepEqual(got, want) {
			t.Errorf("InDir(%q) = %v, want %v", dir, got, want)
		}
	}
}
