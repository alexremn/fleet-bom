// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
)

type physicalLocation struct {
	ArtifactLocation struct{ URI, URIBaseID string }
	Region           struct{ StartLine int }
}

type location struct{ PhysicalLocation physicalLocation }

type message struct{ Text string }

type sarifRun struct {
	AutomationDetails struct{ ID string }
	Properties        struct{ Repository string }
	Tool              struct {
		Driver struct {
			Rules []struct {
				ID         string
				Help       message
				Properties struct {
					Tags             []string
					SecuritySeverity *string `json:"security-severity"`
				}
			}
		}
	}
	Invocations []struct {
		ExecutionSuccessful        bool
		ToolExecutionNotifications []struct {
			Message   message
			Locations []location
		}
	}
	Results []struct {
		RuleID              string
		RuleIndex           int
		Level               string
		Message             message
		Locations           []location
		PartialFingerprints struct{ PrimaryLocationLineHash string }
	}
}

func sarifRuns(t *testing.T, r model.Report) []sarifRun {
	t.Helper()
	var log struct{ Runs []sarifRun }
	if err := json.Unmarshal([]byte(mustRender(t, "sarif", r, render.Options{})), &log); err != nil {
		t.Fatal(err)
	}
	return log.Runs
}

func fingerprints(t *testing.T, r model.Report) []string {
	t.Helper()
	var all []string
	for _, run := range sarifRuns(t, r) {
		for _, result := range run.Results {
			all = append(all, result.PartialFingerprints.PrimaryLocationLineHash)
		}
	}
	return all
}

func TestSARIFHasOneRunPerRepositoryIncludingOneWithoutFindings(t *testing.T) {
	r := fullReport()
	r.Repos = []string{"payments-api", "platform-infra", "team-a/quiet"}

	runs := sarifRuns(t, r)

	var ids, repos []string
	var results []int
	for _, run := range runs {
		ids = append(ids, run.AutomationDetails.ID)
		repos = append(repos, run.Properties.Repository)
		results = append(results, len(run.Results))
	}
	if want := []string{"fleet-bom/payments-api/", "fleet-bom/platform-infra/", "fleet-bom/team-a/quiet/"}; !slices.Equal(ids, want) {
		t.Errorf("automationDetails.id = %v", ids)
	}
	if !slices.Equal(repos, r.Repos) || !slices.Equal(results, []int{3, 3, 0}) {
		t.Errorf("repositories %v with %v results", repos, results)
	}
}

func TestSARIFResultsPointAtTheirRule(t *testing.T) {
	for _, run := range sarifRuns(t, fullReport()) {
		for _, result := range run.Results {
			if got := run.Tool.Driver.Rules[result.RuleIndex].ID; got != result.RuleID {
				t.Errorf("ruleIndex %d is %s, want %s", result.RuleIndex, got, result.RuleID)
			}
		}
	}
}

func TestSARIFFingerprintIsStableWhenTheLineChanges(t *testing.T) {
	component := model.Component{Kind: model.KindImage, Name: "node", Version: "26", File: "Dockerfile", Line: 3}
	before := fingerprints(t, oneFinding(component))
	component.Line = 40

	if after := fingerprints(t, oneFinding(component)); !slices.Equal(before, after) {
		t.Errorf("%v became %v", before, after)
	}
}

func TestSARIFFingerprintsOfEqualComponentsInOneFileAreDistinct(t *testing.T) {
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", Version: "26", File: "Dockerfile", Line: 3})
	second := r.Findings[0]
	second.Component.Line = 9
	r.Findings = append(r.Findings, second)

	got := fingerprints(t, r)

	hash, ordinal, _ := strings.Cut(got[0], ":")
	if len(hash) != 16 || ordinal != "1" || got[1] != hash+":2" {
		t.Errorf("fingerprints = %v", got)
	}
}

func TestSARIFFingerprintOrdinalRestartsInAnotherFile(t *testing.T) {
	r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", Version: "26", File: "a/Dockerfile"})
	second := r.Findings[0]
	second.Component.File = "b/Dockerfile"
	r.Findings = append(r.Findings, second)

	got := fingerprints(t, r)

	if got[0] == got[1] || !strings.HasSuffix(got[0], ":1") || !strings.HasSuffix(got[1], ":1") {
		t.Errorf("fingerprints = %v", got)
	}
}

func TestSARIFSecuritySeverityIsSetForCVERulesOnly(t *testing.T) {
	want := map[model.Severity]string{
		model.SeverityCritical: "9.5", model.SeverityHigh: "7.0", model.SeverityMedium: "4.0", model.SeverityLow: "1.0",
	}
	for severity, score := range want {
		for _, category := range model.Categories {
			r := model.Report{Rules: []*model.Rule{{ID: "X", Severity: severity, Category: category}}}

			got := sarifRuns(t, r)[0].Tool.Driver.Rules[0].Properties

			isCVE := category == "cve"
			if (got.SecuritySeverity != nil) != isCVE || slices.Contains(got.Tags, "security") != isCVE {
				t.Errorf("%s %s: %+v", severity, category, got)
			}
			if isCVE && *got.SecuritySeverity != score {
				t.Errorf("%s: security-severity %s, want %s", severity, *got.SecuritySeverity, score)
			}
			if got.Tags[0] != string(category) {
				t.Errorf("tags = %v", got.Tags)
			}
		}
	}
}

func TestSARIFPathsAreRelativePercentEncodedURIs(t *testing.T) {
	for file, want := range map[string]string{
		"deploy/values.yaml":  "deploy/values.yaml",
		"a b/100%/v#1?.yaml":  "a%20b/100%25/v%231%3F.yaml",
		"c:/x.yaml":           "c%3A/x.yaml",
		"файл/Dockerfile":     "%D1%84%D0%B0%D0%B9%D0%BB/Dockerfile",
		"line\nbreak\x1b.yml": "line%0Abreak%1B.yml",
	} {
		r := oneFinding(model.Component{Kind: model.KindImage, Name: "node", File: file})

		got := sarifRuns(t, r)[0].Results[0].Locations[0].PhysicalLocation.ArtifactLocation

		if got.URI != want || got.URIBaseID != "%SRCROOT%" {
			t.Errorf("%q became %+v, want %s", file, got, want)
		}
	}
}

func TestSARIFEveryRuleHasTheTextsCodeScanningRequires(t *testing.T) {
	for _, rule := range sarifRuns(t, queryReport())[0].Tool.Driver.Rules {
		if rule.Help.Text == "" {
			t.Errorf("rule %s has no help text", rule.ID)
		}
	}
}

func TestSARIFIncompleteWarningIsANotificationOfItsRepositoryAndANoteIsNot(t *testing.T) {
	runs := sarifRuns(t, fullReport())

	if got := runs[0].Invocations[0]; !got.ExecutionSuccessful || len(got.ToolExecutionNotifications) != 0 {
		t.Errorf("payments-api: %+v", got)
	}
	got := runs[1].Invocations[0]
	if got.ExecutionSuccessful || len(got.ToolExecutionNotifications) != 1 {
		t.Fatalf("platform-infra: %+v", got)
	}
	notification := got.ToolExecutionNotifications[0]
	where := notification.Locations[0].PhysicalLocation
	if notification.Message.Text != "yaml: did not find expected key" ||
		where.ArtifactLocation.URI != "k8s/broken.yaml" || where.Region.StartLine != 4 {
		t.Errorf("notification = %+v", notification)
	}
}

func TestSARIFKeepsTheWarningOfARepositoryThatWasNotScanned(t *testing.T) {
	r := model.Report{Warnings: []model.Warning{{Code: model.WarnFetch, Repo: "acme/gone", Message: "404 Not Found"}}}
	for _, repos := range [][]string{nil, {"acme/api", "acme/web"}} {
		r.Repos = repos

		invocation := sarifRuns(t, r)[0].Invocations[0]
		notifications := invocation.ToolExecutionNotifications

		if invocation.ExecutionSuccessful || len(notifications) != 1 || notifications[0].Message.Text != "acme/gone: 404 Not Found" {
			t.Errorf("repositories %v: %+v", repos, invocation)
		}
	}
}
