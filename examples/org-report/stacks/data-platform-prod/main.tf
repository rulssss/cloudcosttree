# Data platform, production: an S3 landing bucket, an SQS queue feeding an
# ingest Lambda, and a DynamoDB table for job state.
# Example for `cloudcosttree org report` -- never applied.

provider "aws" {
  region = "us-east-1"
  default_tags {
    tags = {
      team        = "data"
      environment = "prod"
      service     = "ingest"
    }
  }
}

resource "aws_s3_bucket" "landing" {
  bucket = "acme-data-landing-prod"
}

resource "aws_sqs_queue" "ingest" {
  name                       = "ingest-events"
  visibility_timeout_seconds = 120
}

resource "aws_lambda_function" "ingest" {
  function_name = "ingest-events"
  role          = "arn:aws:iam::111122223333:role/ingest-lambda"
  handler       = "main.handler"
  runtime       = "python3.12"
  filename      = "ingest.zip"
  memory_size   = 1024
  timeout       = 60
}

resource "aws_dynamodb_table" "jobs" {
  name           = "ingest-jobs"
  billing_mode   = "PROVISIONED"
  read_capacity  = 50
  write_capacity = 25
  hash_key       = "job_id"

  attribute {
    name = "job_id"
    type = "S"
  }
}

resource "aws_instance" "etl_worker" {
  ami           = "ami-0abcdef1234567890"
  instance_type = "r6i.xlarge"
}
