// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

func TestComponentsAreOrderedByTheWholeKey(t *testing.T) {
	base := model.Component{Repo: "a", File: "f", Line: 9, Kind: model.KindImage, Name: "n", Version: "1", Raw: "r"}
	with := func(change func(*model.Component)) model.Component {
		c := base
		change(&c)
		return c
	}
	want := []model.Component{
		base,
		with(func(c *model.Component) { c.Raw = "s" }),
		with(func(c *model.Component) { c.Version = "2" }),
		with(func(c *model.Component) { c.Name = "o" }),
		with(func(c *model.Component) { c.Kind = model.KindRuntime }),
		with(func(c *model.Component) { c.Line = 10 }),
		with(func(c *model.Component) { c.File = "g" }),
		with(func(c *model.Component) { c.Repo = "b" }),
	}
	in := slices.Clone(want)
	slices.Reverse(in)
	before := slices.Clone(in)

	got := model.SortComponents(in)

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if !reflect.DeepEqual(in, before) {
		t.Error("the argument was changed")
	}
}

func TestDuplicateComponentsCollapseToTheFirst(t *testing.T) {
	first := model.Component{File: "f", Line: 1, Name: "node", Via: "var.a"}
	second := first
	second.Via = "var.a (var-file prod)"
	if got := model.SortComponents([]model.Component{first, second}); len(got) != 1 || got[0].Via != "var.a" {
		t.Errorf("got %+v", got)
	}
}

func TestKnownIdentityBeatsAnAssumedOne(t *testing.T) {
	known := model.Component{File: "f", Line: 1, Name: "eks"}
	guess := known
	guess.Assumed = "assumed to be EKS"
	if got := model.SortComponents([]model.Component{guess, known}); len(got) != 1 || got[0].Assumed != "" {
		t.Errorf("got %+v", got)
	}
}

// Two registries in one expression give two images with one Raw; dropping one
// would hide it from a query for its qualified name.
func TestImagesThatDifferInTheirQualifiedNameAreNotDuplicates(t *testing.T) {
	a := model.Component{File: "f", Line: 1, Kind: model.KindImage, Name: "node", Raw: "${{ matrix.r }}/node", Qualified: "x.io/node"}
	b := a
	b.Qualified = "a.io/node"
	if got := model.SortComponents([]model.Component{a, b}); len(got) != 2 || got[0].Qualified != "a.io/node" {
		t.Errorf("got %+v", got)
	}
}

// Hidden names must not be lost, and their order must not tell them apart.
func TestComponentsThatDifferInTheirHiddenNameAreKeptInTheirOrder(t *testing.T) {
	place := func(hidden, via string) model.Component {
		return model.Component{File: "f", Line: 1, Kind: model.KindImage, Name: "${var.b}", Hidden: hidden, Via: via}
	}
	in := []model.Component{place("z.io/app", "1"), place("a.io/app", "2"), place("z.io/app", "3"), place("", "4"), place("a.io/app", "5")}
	other := place("z.io/app", "6")
	other.Line = 2
	in = append(in, other)
	findings := make([]model.Finding, len(in))
	for i, c := range in {
		findings[i] = model.Finding{Rule: &model.Rule{ID: "X-1"}, Component: c}
	}

	var components, found string
	for _, c := range model.SortComponents(in) {
		components += c.Via
	}
	for _, f := range model.SortFindings(findings) {
		found += f.Component.Via
	}

	if components != "1246" || found != "1246" {
		t.Errorf("components %s, findings %s, want 1246 for both", components, found)
	}
}

func TestKnownIdentityBeatsAnAssumedOneForEachHiddenName(t *testing.T) {
	known := model.Component{File: "f", Line: 1, Name: "${var.b}", Hidden: "a.io/app"}
	guess, other := known, known
	guess.Assumed, other.Assumed = "a guess", "a guess"
	other.Hidden = "b.io/app"
	got := model.SortComponents([]model.Component{guess, other, known})
	if len(got) != 2 || got[0].Assumed != "" || got[1].Hidden != "b.io/app" {
		t.Errorf("got %+v", got)
	}
}

func TestWarningsAreOrderedAndDeduplicated(t *testing.T) {
	want := []model.Warning{
		{Repo: "a", File: "f", Line: 1, Code: "c", Message: "m"},
		{Repo: "a", File: "f", Line: 1, Code: "c", Message: "n"},
		{Repo: "a", File: "f", Line: 1, Code: "d", Message: "a"},
		{Repo: "a", File: "f", Line: 2, Code: "a"},
		{Repo: "a", File: "g"},
		{Repo: "b"},
	}
	in := append(slices.Clone(want), want...)
	slices.Reverse(in)
	if got := model.SortWarnings(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestFindingsAreOrderedBySeverityRuleAndComponent(t *testing.T) {
	ruleA, ruleB := &model.Rule{ID: "A"}, &model.Rule{ID: "B"}
	finding := func(r *model.Rule, s model.Severity, line int) model.Finding {
		return model.Finding{Rule: r, Severity: s, Outcome: version.Confirmed, Component: model.Component{Line: line}}
	}
	want := []model.Finding{
		finding(ruleB, model.SeverityCritical, 5),
		finding(ruleA, model.SeverityHigh, 2),
		finding(ruleA, model.SeverityHigh, 10),
		finding(ruleB, model.SeverityHigh, 1),
		finding(ruleA, model.SeverityMedium, 1),
		finding(ruleA, model.SeverityLow, 1),
		finding(ruleA, "", 1),
	}
	in := append(slices.Clone(want), want...)
	slices.Reverse(in)
	if got := model.SortFindings(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestSeverities(t *testing.T) {
	for i, s := range model.Severities {
		if s.Rank() != i+1 {
			t.Errorf("%s ranks %d", s, s.Rank())
		}
		if got, err := model.ParseSeverity(string(s)); err != nil || got != s {
			t.Errorf("ParseSeverity(%q) = %q, %v", s, got, err)
		}
	}
	if model.Severity("").Rank() != 0 || model.Severity("urgent").Rank() != 0 {
		t.Error("anything else ranks 0")
	}
	for _, s := range []string{"", "High", " high", "urgent"} {
		if _, err := model.ParseSeverity(s); err == nil {
			t.Errorf("ParseSeverity(%q) must fail", s)
		}
	}
}
