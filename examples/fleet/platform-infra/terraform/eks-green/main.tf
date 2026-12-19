module "eks_green" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 21.0"

  name               = "acme-green"
  kubernetes_version = "1.36"

  vpc_id     = var.vpc_id
  subnet_ids = var.private_subnet_ids

  eks_managed_node_groups = {
    general = {
      instance_types = ["m7i.large"]
      min_size       = 3
      desired_size   = 3
      max_size       = 12
    }
  }
}
