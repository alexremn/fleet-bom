// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/render"
	"github.com/alexremn/fleet-bom/internal/version"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func mustRender(t *testing.T, format string, r model.Report, opts render.Options) string {
	t.Helper()
	var out bytes.Buffer
	if err := render.Render(&out, format, r, opts); err != nil {
		t.Fatalf("Render(%s): %v", format, err)
	}
	return out.String()
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the output:\n%s", path, got)
	}
}

// Rules of the hand-written report, one per severity and category, and a query.
var (
	nodeRule = &model.Rule{
		ID: "NODE-26-JSON-PARSE", Title: "Node.js 26 JSON.parse memory corruption (CVE-2026-143945)",
		Severity: model.SeverityCritical, Category: "cve",
		Remediation: "Upgrade to Node.js 26.15.1 or later.\nRebuild every image that bundles Node.js.\n",
		References:  []string{"https://nodejs.org/en/blog/vulnerability/", "https://example.com/advisory?id=1&lang=en"},
		Source:      "embedded",
	}
	eksRule = &model.Rule{
		ID: "EKS-EOL-VERSIONS", Title: "EKS versions out of standard support",
		Severity: model.SeverityHigh, Category: "eol",
		Remediation: "Upgrade the control plane one minor version at a time.",
		References:  []string{"https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html"},
		Source:      "embedded",
	}
	chartRule = &model.Rule{
		ID: "ACME-OLD_CHART", Title: "Charts from the *old* registry",
		Severity: model.SeverityLow, Category: "deprecation",
		Remediation: "Use the new registry.",
		References:  []string{"https://wiki.example.com/charts"},
		Source:      "rules/acme.yaml",
	}
	queryRule = &model.Rule{ID: "QUERY", Title: "gha-action:actions/*@<5", Source: "query"}
)

func fullReport() model.Report {
	findings := []model.Finding{
		{
			Rule: nodeRule, Severity: model.SeverityCritical, Outcome: version.Confirmed,
			Component: model.Component{
				Kind: model.KindImage, Name: "node", Qualified: "docker.io/library/node", Version: "26.1.0-alpine",
				Raw: "node:${NODE_VERSION}-alpine", Via: "ARG NODE_VERSION", Source: model.SourceDockerfile,
				Repo: "payments-api", File: "Dockerfile", Line: 5, Owners: []string{"@acme/payments"},
			},
		},
		{
			Rule: nodeRule, Severity: model.SeverityCritical, Outcome: version.Possible,
			Reason: `"26-alpine" can resolve to versions inside and outside the selected range`,
			Component: model.Component{
				Kind: model.KindImage, Name: "node", Qualified: "docker.io/library/node", Version: "26-alpine",
				Raw: "node:26-alpine", Source: model.SourceDockerfile,
				Repo: "payments-api", File: "Dockerfile", Line: 12, Owners: []string{"@acme/platform", "@acme/payments"},
			},
		},
		{
			Rule: eksRule, Severity: model.SeverityHigh, Outcome: version.Confirmed,
			Note: "extended support ended",
			Component: model.Component{
				Kind: model.KindPlatform, Name: "eks", Version: "1.31", Raw: "var.cluster_version",
				Via: "var.cluster_version", Source: model.SourceTerraform,
				Repo: "platform-infra", File: "terraform/eks/main.tf", Line: 7, Owners: []string{"@acme/platform"},
			},
		},
		{
			Rule: eksRule, Severity: model.SeverityMedium, Outcome: version.Possible,
			Note: "in extended support, billed extra", Reason: "version unknown: not resolved statically",
			Component: model.Component{
				Kind: model.KindPlatform, Name: "eks", Raw: "${local.version}", Source: model.SourceTerragrunt,
				Repo: "platform-infra", File: "live/prod/eks/terragrunt.hcl", Line: 21,
			},
		},
		{
			Rule: chartRule, Severity: model.SeverityLow, Outcome: version.Confirmed,
			Component: model.Component{
				Kind: model.KindChart, Name: "redis", Version: "17.0.0", Raw: "17.0.0", Source: model.SourceHelm,
				Repo: "payments-api", File: "deploy/chart/Chart.yaml", Line: 9, Owners: []string{"dev@example.com"},
			},
		},
		{
			Rule: queryRule, Outcome: version.Confirmed,
			Reason: `every version "v4" can resolve to is selected`,
			Component: model.Component{
				Kind: model.KindAction, Name: "actions/checkout", Version: "v4", Raw: "actions/checkout@v4",
				Source: model.SourceActions, Repo: "platform-infra", File: ".github/workflows/plan.yml", Line: 14,
			},
		},
	}
	return model.Report{
		ToolVersion: "v0.1.0",
		Command:     "scan",
		Rules:       []*model.Rule{chartRule, eksRule, nodeRule, queryRule},
		Repos:       []string{"payments-api", "platform-infra"},
		Files:       23,
		Components:  57,
		Findings:    model.SortFindings(findings),
		Warnings: model.SortWarnings([]model.Warning{
			{
				Code: model.WarnParse, Repo: "platform-infra", File: "k8s/broken.yaml", Line: 4,
				Message: "yaml: did not find expected key",
			},
			{
				Code: model.NoteUnresolved, Repo: "platform-infra", File: "chart/templates/job.yaml", Line: 9,
				Message: "image name is not known: {{ .Values.image }}",
			},
		}),
	}
}

// oneFinding is a report with a single critical finding on the component.
func oneFinding(c model.Component) model.Report {
	if c.Repo == "" {
		c.Repo = "api"
	}
	if c.Line == 0 {
		c.Line = 1
	}
	return model.Report{
		ToolVersion: "dev", Command: "scan", Rules: []*model.Rule{nodeRule}, Repos: []string{c.Repo},
		Files: 1, Components: 1,
		Findings: []model.Finding{{
			Rule: nodeRule, Severity: model.SeverityCritical, Outcome: version.Confirmed, Component: c,
		}},
	}
}
