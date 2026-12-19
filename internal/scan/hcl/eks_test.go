// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func moduleCall(label, source, setting string) string {
	return "module \"" + label + "\" {\n  source = \"" + source + "\"\n  " + setting + "\n}\n"
}

func TestKubernetesVersionOfAnUnnamedPlatformIsAssumedToBeEKS(t *testing.T) {
	const inputs = "inputs = {\n  cluster_version = \"1.25\"\n}"
	for name, tc := range map[string]struct{ path, content, input, want string }{
		"git source": {"a/main.tf", moduleCall("cluster", "git::https://x.org/modules.git//platform/cluster", `cluster_version = "1.25"`), "cluster_version", "a/main.tf:3 platform eks 1.25"},
		"k8s":        {"a/main.tf", moduleCall("this", "../cluster", `k8s_version = "1.25"`), "k8s_version", "a/main.tf:3 platform eks 1.25"},
		"kubernetes": {"a/main.tf", moduleCall("this", "../cluster", `kubernetes_version = 1.30`), "kubernetes_version", "a/main.tf:3 platform eks 1.30"},
		"terragrunt": {"live/k8s/terragrunt.hcl", inputs, "cluster_version", "live/k8s/terragrunt.hcl:2 platform eks 1.25"},
	} {
		f := files{tc.path: tc.content}
		c := only(t, f)
		if show(c) != tc.want || c.Via != tc.input+" input, assumed eks" ||
			c.Assumed != "assumed to be EKS: nothing names the platform of "+tc.input {
			t.Errorf("%s: got %s, via %q, assumed %q", name, show(c), c.Via, c.Assumed)
		}
		wantWarnings(t, f)
	}
}

func TestNamedEKSVersionIsNotAssumed(t *testing.T) {
	for _, c := range wantComponents(t, files{
		"a/main.tf": moduleCall("eks", "../cluster", `cluster_version = "1.25.3"`) + moduleCall("x", "../cluster", "eks_version = var.v"),
	}, "a/main.tf:3 platform eks 1.25.3", "a/main.tf:7 platform eks ?") {
		if c.Assumed != "" {
			t.Errorf("assumed %q", c.Assumed)
		}
	}
}

func TestVersionInAFormThatEKSDoesNotTakeIsNotAssumedToBeEKS(t *testing.T) {
	for _, v := range []string{"1.0", "1.15.4", "1.6.22", "15.4", "v1.25", "1.29.4-gke.1200", "1.251", "1.2"} {
		f := files{"main.tf": moduleCall("cluster", "../cluster", `cluster_version = "`+v+`"`)}
		wantComponents(t, f)
		wantWarnings(t, f)
	}
}

func TestVersionOfAnotherPlatformIsNotEKS(t *testing.T) {
	for _, m := range [][2]string{
		{"cluster", "./gke"}, {"cluster", "../modules/opensearch"}, {"cluster", "../gke/cluster"},
		{"aks-1", "../cluster"}, {"my_vault", "../cluster"}, {"Consul", "../cluster"}, {"nomad", "../cluster"},
		{"cluster", "Azure/aks/azurerm"}, {"cluster", "terraform-aws-modules/rds-aurora/aws"},
		{"cluster", "app.terraform.io/acme/redshift/aws"}, {"cluster", "acme/cluster/azurerm"},
		{"cluster", "tfr:///terraform-aws-modules/memcached/aws?version=1.0"},
		{"cluster", "git::https://dev.azure.com/org/_git/aks"}, {"cluster", "git@github.com:acme/tf-istio.git?ref=v1"},
		{"cluster", "github.com/acme/modules//linode/cluster"}, {"cluster", "git::https://x.org/lke.git//cluster"},
	} {
		for _, v := range []string{`"1.25"`, "var.v"} {
			f := files{"a/main.tf": moduleCall(m[0], m[1], "cluster_version = "+v)}
			wantComponents(t, f)
			wantWarnings(t, f)
		}
	}
	for _, dir := range []string{"gke", "prod-aks", "doks/x", "oke", "lke", "openshift"} {
		f := files{dir + "/main.tf": moduleCall("cluster", "../cluster", `cluster_version = "1.25"`),
			dir + "/terragrunt.hcl": `inputs = { cluster_version = "1.25" }`}
		wantComponents(t, f)
		wantWarnings(t, f)
	}
}

func TestNameOfAnotherPlatformElsewhereDoesNotHideTheVersion(t *testing.T) {
	for path, source := range map[string]string{
		"infra/data-redis-and-compute/main.tf": "../cluster",
		"infra/azure/main.tf":                  "../cluster",
		"eks-and-gke/main.tf":                  "../cluster",
		"standards/brokers/leaks/main.tf":      "../tokens",
		"a/main.tf":                            "gitlab.com/acme/azure-exit/tf-modules.git//cluster",
		"b/main.tf":                            "git::https://dev.azure.com/org/infra/_git/modules//cluster",
		"c/main.tf":                            "git::git@ssh.dev.azure.com:v3/org/infra/modules//cluster",
		"d/main.tf":                            "git::ssh://git@redis.example.org/google/modules.git//cluster?ref=gke-1",
		"e/main.tf":                            "github.com/istio/modules",
		"f/main.tf":                            "../data-redis-and-compute/cluster",
	} {
		wantComponents(t, files{path: moduleCall("cluster", source, `cluster_version = "1.25"`)}, path+":3 platform eks 1.25")
	}
	wantComponents(t, files{"live/redis/terragrunt.hcl": `inputs = { cluster_version = "1.25" }`}, "live/redis/terragrunt.hcl:1 platform eks 1.25")
}

func TestUnresolvedVersionOfAnUnnamedPlatformIsAnAssumedComponent(t *testing.T) {
	for _, expr := range []string{"var.v", `var.x ? "1.25" : "1.26"`, "local.env.locals.v", "dependency.x.outputs.v"} {
		for _, f := range []files{
			{"main.tf": moduleCall("cluster", "../cluster", "cluster_version = "+expr)},
			{"live/prod/cluster/terragrunt.hcl": "locals { env = read_terragrunt_config(\"env.hcl\") }\ninputs = {\n  cluster_version = " + expr + "\n}"},
		} {
			c := only(t, f)
			if c.Name != "eks" || c.Line != 3 || c.Spec.Known() || c.Assumed == "" {
				t.Errorf("%s: got %s, assumed %q", expr, show(c), c.Assumed)
			}
			wantWarnings(t, f)
		}
	}
}

func TestUnnamedVersionCopiedFromAClusterIsANote(t *testing.T) {
	for _, expr := range []string{"module.x.v", "aws_eks_cluster.a.version", "data.aws_eks_cluster.a.version"} {
		f := files{"main.tf": moduleCall("addons", "../addons", "cluster_version = "+expr)}
		wantComponents(t, f)
		wantWarnings(t, f, "unresolved main.tf:3 ~ cluster declared elsewhere")
	}
}

func TestInputNamedEKSVersionIsAlwaysEKS(t *testing.T) {
	wantComponents(t, files{
		"redis/main.tf":          moduleCall("x", "../gke", `eks_version = "1.25"`),
		"redis/terragrunt.hcl":   "inputs = {\n  eks_version = local.v\n}",
		"redis/a/main.tf":        moduleCall("x", "../gke", `eks_cluster_version = "1.26"`),
		"redis/b/main.tf":        moduleCall("x", "../gke", `eks_version = module.eks.version`),
		"redis/b/terragrunt.hcl": "inputs = {}",
	}, "redis/a/main.tf:3 platform eks 1.26", "redis/main.tf:3 platform eks 1.25", "redis/terragrunt.hcl:2 platform eks ?")
}

func TestStackUnitsAreReadLikeInputs(t *testing.T) {
	comps := wantComponents(t, files{"live/terragrunt.stack.hcl": `locals { v = "1.31" }
unit "eks" {
  source = "git::https://x.org/catalog.git//units/cluster"
  path   = "cluster"
  values = {
    cluster_version = local.v
    image           = "node:26.1.0"
  }
}
stack "data" {
  source = "../stacks/data"
  path   = "data"
  values = { engine = "postgres", engine_version = "13.4" }
}
unit "gke" {
  source = "../gke"
  values = { cluster_version = "1.25" }
}`}, "live/terragrunt.stack.hcl:6 platform eks 1.31", "live/terragrunt.stack.hcl:7 image node 26.1.0",
		"live/terragrunt.stack.hcl:13 platform postgres 13.4")
	if len(comps) > 0 && comps[0].Source != model.SourceTerragrunt {
		t.Errorf("source %q", comps[0].Source)
	}
}

func TestEvidenceForAnotherPlatformDependsOnWhatElseIsNamed(t *testing.T) {
	const version = ` = "1.31"`
	for _, tc := range []struct {
		label, source, input string
		isEKS                bool
	}{
		// not a Kubernetes platform: overruled by the input or by the word k8s or kubernetes
		{"vault", "../modules/kubernetes", "kubernetes_version", true},
		{"vault", "../modules/cluster", "kubernetes_version", true},
		{"redis", "../modules/cluster", "k8s_version", true},
		{"kafka_cluster", "../modules/k8s-cluster", "cluster_version", true},
		{"k8s-vault", "../modules/cluster", "cluster_version", true},
		{"kafka_cluster", "../modules/cluster", "cluster_version", false},
		{"cluster", "terraform-aws-modules/redshift/aws", "cluster_version", false},
		// a cloud: overruled by the word aws
		{"cluster", "git::https://github.com/acme/infra-azure-devops-modules.git//aws/k8s", "cluster_version", true},
		{"aws-cluster", "git::https://github.com/acme/azure-devops.git//cluster", "cluster_version", true},
		{"cluster", "git::https://github.com/acme/azure-modules.git//k8s", "kubernetes_version", false},
		{"cluster", "terraform-google-modules/kubernetes-engine/google", "kubernetes_version", false},
		// another Kubernetes platform: never overruled
		{"gke", "../aws/k8s", "kubernetes_version", false},
		{"cluster", "../aws/aks", "k8s_version", false},
	} {
		f := files{"main.tf": moduleCall(tc.label, tc.source, tc.input+version)}
		var want []string
		if tc.isEKS {
			want = []string{"main.tf:3 platform eks 1.31"}
		}
		wantComponents(t, f, want...)
		wantWarnings(t, f)
	}
}

func TestUnresolvedClusterVersionOfADatabaseIsNotEKS(t *testing.T) {
	for _, name := range []string{"postgres", "postgresql", "mysql", "mariadb", "mongodb", "documentdb", "cassandra"} {
		f := files{"a/main.tf": moduleCall(name, "../cluster", "cluster_version = var.v"), "b/main.tf": moduleCall("db", "../"+name, "cluster_version = var.v")}
		wantComponents(t, f)
		wantWarnings(t, f)
	}
}
