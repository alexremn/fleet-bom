variable "lambda_bucket" {
  description = "Bucket that holds the function packages."
  type        = string
  default     = "acme-lambda-packages"
}

variable "lambda_role_arn" {
  description = "Execution role of the functions."
  type        = string
}

variable "ecs_execution_role_arn" {
  description = "Role that pulls images and writes logs for ECS tasks."
  type        = string
}

variable "code_file_system_id" {
  description = "EFS file system with the released service code."
  type        = string
}
