// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
)

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	return doc
}

func checkKeys(t *testing.T, name string, object any, want string) {
	t.Helper()
	got := slices.Sorted(maps.Keys(object.(map[string]any)))
	keys := strings.Fields(want)
	slices.Sort(keys)
	if !slices.Equal(got, keys) {
		t.Errorf("%s has keys %v, want %v", name, got, keys)
	}
}

func TestJSONHasTheDocumentedKeySet(t *testing.T) {
	doc := decode(t, mustRender(t, "json", fullReport(), render.Options{}))

	checkKeys(t, "the report", doc, "schema_version tool command summary findings warnings notes")
	checkKeys(t, "tool", doc["tool"], "name version")
	checkKeys(t, "summary", doc["summary"],
		"repos files components findings confirmed possible by_severity complete")
	checkKeys(t, "by_severity", doc["summary"].(map[string]any)["by_severity"], "critical high medium low")
	for _, finding := range doc["findings"].([]any) {
		checkKeys(t, "a finding", finding, "rule_id title severity category match reason note repo file line "+
			"kind name qualified version raw via source owners remediation references")
	}
	checkKeys(t, "a warning", doc["warnings"].([]any)[0], "code repo file line message")
	checkKeys(t, "a note", doc["notes"].([]any)[0], "code repo file line message")
}

func TestJSONNamesTheExpressionOfAQuery(t *testing.T) {
	doc := decode(t, mustRender(t, "json", queryReport(), render.Options{}))

	if doc["command"] != "query" || doc["query"] != "gha-action:actions/*@<5" {
		t.Errorf("command %v, query %v", doc["command"], doc["query"])
	}
}

func TestJSONFormatsContainNoNull(t *testing.T) {
	bare := model.Rule{ID: "X", Severity: model.SeverityLow}
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", File: "Dockerfile"})
	r.Rules, r.Findings[0].Rule = []*model.Rule{&bare}, &bare

	for _, format := range []string{"json", "sarif"} {
		for _, report := range []model.Report{{}, r} {
			if got := mustRender(t, format, report, render.Options{}); strings.Contains(got, "null") {
				t.Errorf("%s contains null:\n%s", format, got)
			}
		}
	}
}

func TestJSONIncompleteScanIsNotComplete(t *testing.T) {
	r := fullReport()
	for _, want := range []bool{false, true} {
		doc := decode(t, mustRender(t, "json", r, render.Options{}))
		if got := doc["summary"].(map[string]any)["complete"]; got != want {
			t.Errorf("complete = %v, want %v", got, want)
		}
		r.Warnings = slices.DeleteFunc(r.Warnings, model.Warning.Incomplete)
	}
}
