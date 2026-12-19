# The first cluster, written before the registry module was adopted.
resource "aws_eks_cluster" "legacy" {
  name     = "acme-legacy"
  role_arn = aws_iam_role.cluster.arn
  version  = var.cluster_version

  vpc_config {
    subnet_ids              = var.private_subnet_ids
    endpoint_private_access = true
    endpoint_public_access  = false
  }

  depends_on = [aws_iam_role_policy_attachment.cluster]
}

data "aws_ssm_parameter" "node_ami" {
  name = "/aws/service/eks/optimized-ami/${aws_eks_cluster.legacy.version}/amazon-linux-2/recommended/image_id"
}

resource "aws_launch_template" "nodes" {
  name_prefix = "acme-legacy-nodes-"
  image_id    = data.aws_ssm_parameter.node_ami.value

  metadata_options {
    http_tokens = "required"
  }

  user_data = base64encode(<<-EOT
    #!/bin/bash
    set -o errexit
    /etc/eks/bootstrap.sh ${aws_eks_cluster.legacy.name} \
      --kubelet-extra-args '--feature-gates=NodeSwap=true,KubeletTracing=false,GracefulNodeShutdown=true'
  EOT
  )
}

resource "aws_eks_node_group" "legacy" {
  cluster_name    = aws_eks_cluster.legacy.name
  node_group_name = "general"
  node_role_arn   = aws_iam_role.nodes.arn
  subnet_ids      = var.private_subnet_ids
  instance_types  = ["m6i.large"]

  launch_template {
    id      = aws_launch_template.nodes.id
    version = aws_launch_template.nodes.latest_version
  }

  scaling_config {
    min_size     = 3
    desired_size = 3
    max_size     = 9
  }

  depends_on = [aws_iam_role_policy_attachment.nodes]
}

module "eks_blue" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 20.0"

  cluster_name    = "acme-blue"
  cluster_version = "1.33"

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
