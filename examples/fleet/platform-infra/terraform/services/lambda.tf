resource "aws_lambda_function" "webhook_router" {
  function_name = "webhook-router"
  role          = var.lambda_role_arn
  handler       = "index.handler"
  runtime       = "nodejs26.x"
  architectures = ["arm64"]
  memory_size   = 256
  timeout       = 10

  s3_bucket = var.lambda_bucket
  s3_key    = "webhook-router/package.zip"
}

resource "aws_lambda_function" "statement_export" {
  function_name = "statement-export"
  role          = var.lambda_role_arn
  handler       = "export.handler"
  runtime       = "python3.12"
  architectures = ["arm64"]
  memory_size   = 1024
  timeout       = 300

  s3_bucket = var.lambda_bucket
  s3_key    = "statement-export/package.zip"
}
