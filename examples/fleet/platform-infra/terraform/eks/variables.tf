variable "cluster_version" {
  description = "Kubernetes version of the legacy cluster."
  type        = string
  default     = "1.31"
}

variable "vpc_id" {
  description = "VPC that holds all clusters."
  type        = string
}

variable "private_subnet_ids" {
  description = "Private subnets, one per availability zone."
  type        = list(string)
}
