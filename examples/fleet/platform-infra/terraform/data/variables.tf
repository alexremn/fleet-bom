variable "db_subnet_group_name" {
  description = "Subnet group of the database subnets."
  type        = string
}

variable "vpc_security_group_ids" {
  description = "Security groups that let the services reach the databases."
  type        = list(string)
}
