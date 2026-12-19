variable "vpc_id" {
  description = "VPC that holds all clusters."
  type        = string
}

variable "private_subnet_ids" {
  description = "Private subnets, one per availability zone."
  type        = list(string)
}
