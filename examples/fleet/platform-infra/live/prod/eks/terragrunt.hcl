terraform {
  source = "tfr:///terraform-aws-modules/eks/aws?version=20.8.4"
}

include "root" {
  path = find_in_parent_folders()
}

# Release 20.x of the module does not work with version 6 of the provider.
generate "versions" {
  path      = "versions_override.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<-EOT
    terraform {
      required_providers {
        aws = {
          source  = "hashicorp/aws"
          version = "~> 5.80"
        }
      }
    }
  EOT
}

inputs = {
  cluster_name    = "acme-prod"
  cluster_version = "1.32"

  vpc_id     = "vpc-0a1b2c3d4e5f60718"
  subnet_ids = ["subnet-0a1b2c3d4e5f60718", "subnet-0b1c2d3e4f5a60718", "subnet-0c1d2e3f4a5b60718"]

  eks_managed_node_groups = {
    general = {
      instance_types = ["m7i.xlarge"]
      min_size       = 3
      desired_size   = 6
      max_size       = 20
    }
  }
}
