// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"strings"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

func TestGatesInAHeredocInsideBase64encode(t *testing.T) {
	comps := wantComponents(t, files{"main.tf": `resource "aws_launch_template" "nodes" {
  user_data = base64encode(<<-EOT
    #!/bin/bash
    /etc/eks/bootstrap.sh ${var.name} \
      --kubelet-extra-args '--feature-gates=NodeSwap=true,KubeletTracing=false'
    cat <<EOF > /etc/kubelet.yaml
    featureGates:
      WinDSR: true
      ${var.extra}
      WinOverlay: false
    EOF
  EOT
  )
}`},
		"main.tf:5 k8s-feature-gate KubeletTracing KubeletTracing=false",
		"main.tf:5 k8s-feature-gate NodeSwap NodeSwap=true",
		"main.tf:8 k8s-feature-gate WinDSR WinDSR=true",
		"main.tf:10 k8s-feature-gate WinOverlay WinOverlay=false")
	if comps[0].Via != "--feature-gates flag" || comps[2].Via != "featureGates map" {
		t.Errorf("via %q, %q", comps[0].Via, comps[2].Via)
	}
}

func TestGatesInArgumentLists(t *testing.T) {
	wantComponents(t, files{"main.tf": `module "api" {
  source = "./api"
  args = [
    "--v=2",
    "--feature-gates=NodeSwap=true",
    "--feature-gates",
    "WinDSR=true,${local.more}",
  ]
  nested { bootstrap_extra_args = "--kubelet-extra-args '--feature-gates=JobManagedBy=true'" }
}
locals { more = "WinOverlay=true" }`},
		"main.tf:5 k8s-feature-gate NodeSwap NodeSwap=true",
		"main.tf:7 k8s-feature-gate WinDSR WinDSR=true",
		"main.tf:7 k8s-feature-gate WinOverlay WinOverlay=true",
		"main.tf:9 k8s-feature-gate JobManagedBy JobManagedBy=true")
}

func TestGateAfterAnInterpolationIsNotLost(t *testing.T) {
	f := files{"main.tf": `locals {
  args = "--feature-gates=NodeSwap=${var.swap},WinDSR=true"
}`}
	wantComponents(t, f, "main.tf:2 k8s-feature-gate NodeSwap NodeSwap", "main.tf:2 k8s-feature-gate WinDSR WinDSR=true")
}

func TestGateListFromAReference(t *testing.T) {
	wantComponents(t, files{"main.tf": `locals {
  list = "NodeSwap=true"
  args = "--feature-gates=${local.list}"
  user = "run ${local.args}"
}`}, "main.tf:3 k8s-feature-gate NodeSwap NodeSwap=true")
}

func TestTemplatedGateListIsANote(t *testing.T) {
	for _, expr := range []string{
		`"--feature-gates=${var.gates}"`, `"--feature-gates=WinDSR=true,${join(",", var.gates)}"`,
		`format("--feature-gates=%s", var.gates)`, `["--feature-gates", var.gates]`, `{ featureGates = var.gates }`,
	} {
		f := files{"main.tf": "locals {\n  args = " + expr + "\n}"}
		wantWarnings(t, f, "unresolved main.tf:2 ~ feature gate list is templated")
	}
}

func TestGatesWrittenAsHCLMaps(t *testing.T) {
	wantComponents(t, files{"main.tf": `resource "helm_release" "x" {
  values = [yamlencode({
    kubelet = {
      featureGates = {
        NodeSwap = true
        WinDSR   = var.windsr
      }
      extraArgs = { "feature-gates" = "WinOverlay=true" }
      list      = [{ name = "feature-gates", value = "JobManagedBy=true" }]
    }
  })]
  set {
    name  = "controller.featureGates.KubeletTracing"
    value = "false"
  }
}`},
		"main.tf:5 k8s-feature-gate NodeSwap NodeSwap=true",
		"main.tf:6 k8s-feature-gate WinDSR WinDSR",
		"main.tf:8 k8s-feature-gate WinOverlay WinOverlay=true",
		"main.tf:9 k8s-feature-gate JobManagedBy JobManagedBy=true",
		"main.tf:14 k8s-feature-gate KubeletTracing KubeletTracing=false")
}

func TestGateInAVariableFileIsReportedThere(t *testing.T) {
	comps := wantComponents(t, files{
		"main.tf":     "variable \"args\" {\n  default = \"--feature-gates=NodeSwap=true\"\n}",
		"prod.tfvars": "args = \"--feature-gates=WinDSR=true\"",
	}, "main.tf:2 k8s-feature-gate NodeSwap NodeSwap=true", "prod.tfvars:1 k8s-feature-gate WinDSR WinDSR=true")
	if comps[1].Via != "--feature-gates flag (var-file prod.tfvars)" {
		t.Errorf("via %q", comps[1].Via)
	}
}

func TestEscapedNewlineInAQuotedStringKeepsTheLine(t *testing.T) {
	wantComponents(t, files{"main.tf": "locals {\n  a = \"x\\ny\\n--feature-gates=NodeSwap=true\"\n}"},
		"main.tf:2 k8s-feature-gate NodeSwap NodeSwap=true")
}

func TestTemplatedPartOfAGateMapIsANote(t *testing.T) {
	wantWarnings(t, files{"main.tf": `locals {
  config = <<-EOT
    featureGates:
      WinDSR: ${var.windsr}
      %{ if var.swap }
      NodeSwap: true
      %{ endif }
    other: 1
    ${var.unrelated}
  EOT
}`}, "unresolved main.tf:5 ~ feature gate list is templated")
}

func TestUnderscoreSpellingOfTheFlag(t *testing.T) {
	f := files{"main.tf": `locals {
  a = "kubelet --feature_gates=NodeSwap=true"
  b = ["--feature_gates", "WinDSR=true"]
  c = { feature_gates = "WinOverlay=true" }
  d = "--feature_gates=${var.x}"
  e = "run ${local.a}"
}`}
	comps := wantComponents(t, f, "main.tf:2 k8s-feature-gate NodeSwap NodeSwap=true",
		"main.tf:3 k8s-feature-gate WinDSR WinDSR=true", "main.tf:4 k8s-feature-gate WinOverlay WinOverlay=true")
	if len(comps) > 0 && comps[0].Via != "--feature-gates flag" {
		t.Errorf("via %q", comps[0].Via)
	}
	wantWarnings(t, f, "unresolved main.tf:5 ~ templated")
}

func TestManyGatesInALongTextAreReadInLinearTime(t *testing.T) {
	// One line with all gates, and one gate per line, behind a long text.
	filler, gate := strings.Repeat("# "+strings.Repeat("x", 80)+"\n", 4_000), "NodeSwap=true"
	for name, text := range map[string]string{
		"line":  filler + "kubelet --feature-gates=" + strings.Repeat(gate+",", 45_000) + "${var.x}\n",
		"lines": filler + strings.Repeat("kubelet --feature-gates="+gate+" ${var.x}\n", 5_000),
		"list":  "",
	} {
		f := files{"main.tf": "locals {\n  a = <<EOT\n" + text + "EOT\n}\n"}
		if name == "list" {
			f = files{"main.tf": `locals { a = ["--feature-gates", "` + strings.Repeat(gate+",", 90_000) + `${var.x}"] }`}
		}
		start := time.Now()
		comps, _ := hcl.Extract(f.repo())
		if len(comps) == 0 {
			t.Errorf("%s: no gates", name)
		}
		if spent := time.Since(start); spent > 10*time.Second {
			t.Errorf("%s: took %s", name, spent)
		}
	}
}
