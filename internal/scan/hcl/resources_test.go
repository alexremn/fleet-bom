// SPDX-License-Identifier: Apache-2.0

package hcl_test

import (
	"errors"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
)

func TestRequiredProviders(t *testing.T) {
	comps := wantComponents(t, files{"versions.tf": `terraform {
  required_version = ">= 1.5"
  required_providers {
    aws = {
      source  = "Registry.Terraform.io/HashiCorp/aws"
      version = "~> 5.80"
    }
    random = "~> 3.0"
    null = {
      version = ">= 3.0, < 4.0"
    }
    datadog = {
      source = "DataDog/datadog"
    }
    time = {}
  }
}`},
		"versions.tf:6 terraform-provider hashicorp/aws ~> 5.80",
		"versions.tf:8 terraform-provider hashicorp/random ~> 3.0",
		"versions.tf:10 terraform-provider hashicorp/null >= 3.0, < 4.0",
		"versions.tf:12 terraform-provider datadog/datadog ?",
		"versions.tf:15 terraform-provider hashicorp/time ?")
	if comps[0].Raw != "~> 5.80" || comps[3].Spec.Reason() != "no version constraint" {
		t.Errorf("got %+v and %+v", comps[0], comps[3])
	}
}

func TestClusterWithoutAVersionIsUnknownAtTheBlock(t *testing.T) {
	wantComponents(t, files{"main.tf": cluster("null")}, "main.tf:1 platform eks ?")
	c := only(t, files{"main.tf": "\nresource \"aws_eks_cluster\" \"x\" {\n  name = \"x\"\n}"})
	if c.Line != 2 || c.Spec.Reason() != "no version set (AWS picks the default)" || c.Raw != `resource "aws_eks_cluster" "x"` {
		t.Errorf("got %+v", c)
	}
}

func TestBothVersionInputsOfEKSModules(t *testing.T) {
	wantComponents(t, files{"main.tf": `module "blue" {
  source          = "terraform-aws-modules/eks/aws"
  version         = "~> 20.0"
  cluster_version = "1.33"
}
module "green" {
  source             = "git::https://example.com/terraform-aws-EKS.git?ref=v21"
  kubernetes_version = "1.36"
}
module "eks" {
  source          = "../../modules/cluster"
  cluster_version = "1.34"
}`}, "main.tf:4 platform eks 1.33", "main.tf:8 platform eks 1.36", "main.tf:12 platform eks 1.34")
}

func TestModuleThatIsNotEKSIsNotReported(t *testing.T) {
	f := files{"main.tf": `module "gke" {
  source             = "terraform-google-modules/kubernetes-engine/google"
  kubernetes_version = "1.31"
}`}
	wantComponents(t, f)
	wantWarnings(t, f)
}

func TestDatabaseEngineAndVersionArePairedInOneBlock(t *testing.T) {
	wantComponents(t, files{"rds.tf": `resource "aws_rds_cluster" "a" {
  engine         = "aurora-postgresql"
  engine_version = "15.4"
}
resource "aws_db_instance" "b" {
  engine         = "mysql"
  engine_version = var.mysql
}
resource "aws_rds_global_cluster" "c" {
  engine = "aurora-mysql"
}
module "db" {
  source         = "terraform-aws-modules/rds/aws"
  engine         = "postgres"
  engine_version = 16
}
module "other" {
  source = "./warp"
  engine = "warp"
}
resource "aws_rds_cluster" "d" {
  engine_version = "8.0.mysql_aurora.3.05.2"
  engine         = "aurora-mysql"
}`},
		"rds.tf:3 platform aurora-postgresql 15.4",
		"rds.tf:7 platform mysql ?",
		"rds.tf:10 platform aurora-mysql ?",
		"rds.tf:15 platform postgres 16",
		"rds.tf:22 platform aurora-mysql 8.0.mysql_aurora.3.05.2")
}

func TestUnresolvedEngineIsANote(t *testing.T) {
	f := files{"rds.tf": `resource "aws_rds_cluster" "a" {
  engine         = var.engine
  engine_version = "15.4"
}
resource "aws_db_instance" "replica" {
  engine_version = "15.4"
}`}
	wantComponents(t, f)
	wantWarnings(t, f, "unresolved rds.tf:2 ~ var.engine has no default", "unresolved rds.tf:5 ~ engine")
}

func TestEveryEngineAConditionCanChooseIsReported(t *testing.T) {
	wantComponents(t, files{"rds.tf": `resource "aws_rds_cluster" "a" {
  engine         = var.pg ? "aurora-postgresql" : "aurora-mysql"
  engine_version = "15.4"
}`}, "rds.tf:3 platform aurora-mysql 15.4", "rds.tf:3 platform aurora-postgresql 15.4")
}

func TestLambdaRuntimes(t *testing.T) {
	comps := wantComponents(t, files{"lambda.tf": `resource "aws_lambda_function" "a" {
  runtime = "nodejs26.x"
}
resource "aws_lambda_function" "b" {
  runtime = "python3.12"
}
resource "aws_lambda_function" "c" {
  runtime = "provided.al2023"
}
resource "aws_lambda_function" "image" {
  package_type = "Image"
}
module "fn" {
  source  = "terraform-aws-modules/lambda/aws"
  runtime = var.runtime
}
variable "runtime" { default = "nodejs24.x" }
resource "aws_lambda_function" "d" {
  runtime = "nodejs${var.node}.x"
}
resource "aws_lambda_function" "e" {
  runtime = var.new ? "nodejs26.x" : "nodejs24.x"
}`},
		"lambda.tf:2 runtime node 26", "lambda.tf:5 runtime python 3.12", "lambda.tf:15 runtime node 24",
		"lambda.tf:19 runtime node ?", "lambda.tf:22 runtime node 24?", "lambda.tf:22 runtime node 26?")
	if comps[0].Raw != "nodejs26.x" || comps[0].Via != "lambda runtime" {
		t.Errorf("got %+v", comps[0])
	}
}

func TestUnresolvedLambdaRuntimeIsANote(t *testing.T) {
	wantWarnings(t, files{"lambda.tf": "resource \"aws_lambda_function\" \"a\" {\n  runtime = var.runtime\n}"},
		"unresolved lambda.tf:2 ~ var.runtime has no default")
}

func TestTerragruntInputsWithASource(t *testing.T) {
	comps := wantComponents(t, files{"live/prod/cluster/terragrunt.hcl": `terraform {
  source = "tfr:///terraform-aws-modules/eks/aws?version=20.8.4"
}
include "root" {
  path = find_in_parent_folders()
}
inputs = {
  cluster_version = "1.32"
  runtime         = "nodejs26.x"
  engine          = "postgres"
  engine_version  = local.pg
}
locals { pg = "15.4" }
`}, "live/prod/cluster/terragrunt.hcl:8 platform eks 1.32",
		"live/prod/cluster/terragrunt.hcl:9 runtime node 26",
		"live/prod/cluster/terragrunt.hcl:11 platform postgres 15.4")
	if comps[0].Source != model.SourceTerragrunt {
		t.Errorf("source %q", comps[0].Source)
	}
}

func TestTerragruntDirectoryNamedEKSCountsLikeTheSource(t *testing.T) {
	const inputs = "inputs = {\n  cluster_version = \"1.32\"\n}"
	wantComponents(t, files{
		"live/prod/eks/terragrunt.hcl":     inputs,
		"live/prod/gke/terragrunt.hcl":     inputs,
		"live/stage/eks-blue/cluster.hcl":  "terraform {\n  source = local.unknown\n}\n" + inputs,
		"live/stage/eks-green/service.hcl": "terraform {\n  source = \"../modules/cluster\"\n}\n" + inputs,
	}, "live/prod/eks/terragrunt.hcl:2 platform eks 1.32", "live/stage/eks-blue/cluster.hcl:5 platform eks 1.32",
		"live/stage/eks-green/service.hcl:5 platform eks 1.32")
}

func TestTerragruntInputsBuiltWithMerge(t *testing.T) {
	f := files{"eks/terragrunt.hcl": `locals {
  common = { cluster_version = "1.31" }
}
inputs = merge(
  local.common,
  include.root.locals.shared,
  { kubernetes_version = "1.36" },
)`}
	comps := wantComponents(t, f, "eks/terragrunt.hcl:2 platform eks ?", "eks/terragrunt.hcl:7 platform eks 1.36")
	if comps[0].Via != "may be overridden: include.root.locals.shared is not known statically" {
		t.Errorf("via %q", comps[0].Via)
	}
	wantWarnings(t, f, "unresolved eks/terragrunt.hcl:4 ~ inputs")
}

func TestInputsThatCannotBeReadAreANote(t *testing.T) {
	wantWarnings(t, files{"eks/terragrunt.hcl": "inputs = local.env.inputs\nlocals { env = read_terragrunt_config(\"env.hcl\") }"},
		"unresolved eks/terragrunt.hcl:1 ~ read_terragrunt_config()")
}

func TestSyntaxErrorIsOneWarningAndTheOtherFilesStillCount(t *testing.T) {
	f := files{
		"a.tf":        "resource \"x\" {\n  a = \n}\n}\n",
		"main.tf":     cluster("var.v"),
		"vars.tf":     `variable "v" { default = "1.31" }`,
		"bad.tfvars":  "v = = 1\n",
		"good.tfvars": `v = "1.32"`,
	}
	wantComponents(t, f, "main.tf:2 platform eks 1.31", "main.tf:2 platform eks 1.32")
	wantWarnings(t, f, "parse-error a.tf:2", "parse-error bad.tfvars:1")
}

func TestUnreadableFileIsAWarning(t *testing.T) {
	repo := files{"a.tf": "", "b.tf": cluster(`"1.31"`)}.repo()
	read := repo.Read
	repo.Read = func(path string) ([]byte, error) {
		if path == "a.tf" {
			return nil, errors.New("denied")
		}
		return read(path)
	}
	comps, warnings := hcl.Extract(repo)
	if len(comps) != 1 || len(warnings) != 1 || warnings[0].Code != model.WarnRead {
		t.Errorf("got %+v, %+v", comps, warnings)
	}
}

func TestLockFileAndOtherTypesAreNotRead(t *testing.T) {
	f := files{".terraform.lock.hcl": "((((", "main.yaml": "((((", "lonely.tfvars": "(((("}
	wantComponents(t, f)
	wantWarnings(t, f)
}

func TestFileWithAByteOrderMarkIsRead(t *testing.T) {
	wantComponents(t, files{"main.tf": "\ufeff" + cluster(`"1.31"`)}, "main.tf:2 platform eks 1.31")
}

func TestNameFromATableByUnknownKeyReportsEveryRow(t *testing.T) {
	wantComponents(t, files{"main.tf": `resource "aws_lambda_function" "a" {
  runtime = local.env[var.env].runtime
}
resource "aws_rds_cluster" "b" {
  engine         = lookup(local.env, var.env, {}).engine
  engine_version = local.env[var.env].version
}
locals {
  env = {
    prod = { runtime = "nodejs26.x", engine = "aurora-postgresql", version = "13.4" }
    dev  = { runtime = "python3.12", engine = "aurora-mysql", version = "15.4" }
  }
}`},
		"main.tf:2 runtime node 26?", "main.tf:2 runtime python 3.12?",
		"main.tf:6 platform aurora-mysql ?", "main.tf:6 platform aurora-postgresql ?")
}

func TestNameFromForEachReportsEveryElement(t *testing.T) {
	f := files{"main.tf": `resource "aws_lambda_function" "a" {
  for_each = local.functions
  runtime  = each.value.runtime
}
module "b" {
  source   = "./fn"
  for_each = toset(["nodejs24.x"])
  runtime  = each.value
}
resource "aws_lambda_function" "c" {
  runtime = each.value.runtime
}
locals {
  functions = {
    api = { runtime = "nodejs26.x" }
    job = { runtime = "python3.12" }
  }
}`}
	wantComponents(t, f, "main.tf:3 runtime node 26?", "main.tf:3 runtime python 3.12?", "main.tf:8 runtime node 24?")
	wantWarnings(t, f, "unresolved main.tf:11 ~ each.value.runtime")
}

func TestTerragruntInputImages(t *testing.T) {
	comps := wantComponents(t, files{"live/web/terragrunt.hcl": `inputs = merge(local.common, {
  image = "node:26.1.0"
  jobs  = [{ image_uri = "php:8.2" }]
})
locals { common = { sidecar = { image = "redis:7" } } }`},
		"live/web/terragrunt.hcl:2 image node 26.1.0", "live/web/terragrunt.hcl:3 image php 8.2",
		"live/web/terragrunt.hcl:5 image redis 7")
	if comps[0].Source != model.SourceTerragrunt {
		t.Errorf("source %q", comps[0].Source)
	}
}

func TestNodeGroupVersion(t *testing.T) {
	f := files{"main.tf": `resource "aws_eks_node_group" "a" {
  version = "1.31"
}
resource "aws_eks_node_group" "b" {
  version = var.v
}
resource "aws_eks_node_group" "c" {
  node_group_name = "follows-the-cluster"
}`}
	wantComponents(t, f, "main.tf:2 platform eks 1.31", "main.tf:5 platform eks ?")
	wantWarnings(t, f)
}

func TestVersionOfAClusterDeclaredElsewhereIsANote(t *testing.T) {
	for _, expr := range []string{
		"module.eks.cluster_version", "module.eks[0].cluster_version", "module.eks[each.key].cluster_version",
		"data.aws_eks_cluster.x.version", "aws_eks_cluster.x.version", "(aws_eks_cluster.x[0].version)", `"${module.eks.v}"`,
	} {
		f := files{"main.tf": "module \"eks_addons\" {\n  cluster_version = " + expr + "\n}\n" +
			"resource \"aws_eks_node_group\" \"x\" {\n  version = " + expr + "\n}"}
		wantComponents(t, f)
		wantWarnings(t, f, "unresolved main.tf:2 ~ declared elsewhere", "unresolved main.tf:5 ~ declared elsewhere")
	}
}

func TestProviderBlockVersion(t *testing.T) {
	wantComponents(t, files{
		"main.tf": `provider "aws" {
  version = "~> 2.70"
}
provider "datadog" { version = "2.1.0" }
provider "random" {}`,
		"versions.tf": "terraform {\n  required_providers {\n    datadog = { source = \"DataDog/datadog\", version = \"~> 2\" }\n  }\n}",
	}, "main.tf:2 terraform-provider hashicorp/aws ~> 2.70", "main.tf:4 terraform-provider datadog/datadog 2.1.0",
		"versions.tf:3 terraform-provider datadog/datadog ~> 2")
}

func TestClusterResourceIsReportedWhateverItsVersionRefersTo(t *testing.T) {
	for _, expr := range []string{
		"module.eks.cluster_version", "data.aws_eks_cluster.x.version", "aws_eks_cluster.x.version",
		"data.aws_ssm_parameter.v.value", "data.aws_eks_cluster_versions.v.cluster_versions[0].cluster_version",
	} {
		f := files{"main.tf": cluster(expr)}
		wantComponents(t, f, "main.tf:2 platform eks ?")
		wantWarnings(t, f)
	}
}

func TestVersionFromAnythingButAClusterIsUnknown(t *testing.T) {
	for _, expr := range []string{
		"data.aws_ssm_parameter.v.value", "data.aws_eks_cluster_versions.v.cluster_versions[0].cluster_version",
		"aws_ssm_parameter.v.value", "terraform_data.v[0].output", "data.aws_eks_cluster_versions.v[each.key].x",
	} {
		f := files{"main.tf": "module \"eks\" {\n  cluster_version = " + expr + "\n}\n" +
			"resource \"aws_eks_node_group\" \"x\" {\n  version = " + expr + "\n}"}
		wantComponents(t, f, "main.tf:2 platform eks ?", "main.tf:5 platform eks ?")
		wantWarnings(t, f)
	}
}

func TestChartOfAHelmRelease(t *testing.T) {
	f := files{"helm.tf": `variable "redis" { default = "17.0.0" }
resource "helm_release" "a" {
  repository = "https://charts.example.com"
  chart      = "redis"
  version    = var.redis
}
resource "helm_release" "b" {
  chart = "oci://registry.example.com/charts/Kafka"
}
resource "helm_release" "c" {
  chart   = "${path.module}/charts/web"
  version = var.web
}
resource "helm_release" "d" {
  chart   = var.chart
  version = "1.0.0"
}
resource "helm_release" "e" {
  chart   = local.chart
  version = "2.0.0"
}
locals { chart = "mysql" }`}
	comps := wantComponents(t, f, "helm.tf:5 helm-chart redis 17.0.0", "helm.tf:8 helm-chart kafka ?",
		"helm.tf:12 helm-chart web ?", "helm.tf:20 helm-chart local.chart 2.0.0")
	if comps[1].Spec.Reason() != "no version set (Helm takes the latest)" || comps[3].Hidden != "mysql" {
		t.Errorf("got %+v and %+v", comps[1], comps[3])
	}
	wantWarnings(t, f, "unresolved helm.tf:15 ~ chart not resolved statically: var.chart: var.chart has no default")
}

func TestPackagedChartOfAHelmRelease(t *testing.T) {
	f := files{"helm.tf": `resource "helm_release" "a" {
  chart = "https://c.example.com/redis-17.0.0.tgz"
}
resource "helm_release" "b" {
  chart = "./"
}
resource "helm_release" "c" {
  chart = local.chart
}
locals { chart = "./mysql-9.1.0.tgz" }`}
	wantComponents(t, f, "helm.tf:2 helm-chart redis 17.0.0", "helm.tf:8 helm-chart local.chart 9.1.0")
	wantWarnings(t, f)
}
