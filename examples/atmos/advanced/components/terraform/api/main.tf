provider "aws" {
  region = var.region
}

resource "aws_lambda_function" "handler" {
  function_name = "api-handler"
  handler       = "index.handler"
  runtime       = "nodejs20.x"
  memory_size   = var.memory_size
  region        = var.region
}

resource "aws_dynamodb_table" "main" {
  name           = "api-table"
  billing_mode   = var.billing_mode
  read_capacity  = var.read_capacity
  write_capacity = var.write_capacity
  hash_key       = "id"
  region         = var.region

  attribute {
    name = "id"
    type = "S"
  }
}
