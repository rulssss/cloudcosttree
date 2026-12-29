terraform {
  required_version = ">= 1.5"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
    archive = {
      source  = "hashicorp/archive"
      version = "~> 2.4"
    }
  }
}

provider "aws" {
  region = var.region
  # Tags on every resource: Cost Explorer can only split the bill by tags the
  # resources have (activate them as cost allocation tags in Billing).
  default_tags {
    tags = {
      Project     = var.name
      Environment = var.environment
      Owner       = var.owner
    }
  }
}

variable "name" {
  type        = string
  default     = "orders-api"
  description = "Prefix of every resource name."
}

variable "environment" {
  type        = string
  default     = "dev"
  description = "dev or prod: decides the sizes and what is kept for how long."
  validation {
    condition     = contains(["dev", "prod"], var.environment)
    error_message = "environment must be dev or prod."
  }
}

variable "owner" {
  type        = string
  default     = "platform-team"
  description = "Who answers for the cost."
}

variable "region" {
  type    = string
  default = "us-east-1"
}

variable "budget_email" {
  type        = string
  default     = ""
  description = "Gets an email when the month is forecast to pass the budget. Empty creates no budget."
}

locals {
  id = "${var.name}-${var.environment}"
  size = {
    dev  = { memory_mb = 256, log_days = 7, max_rps = 20, budget_usd = "10" }
    prod = { memory_mb = 512, log_days = 30, max_rps = 200, budget_usd = "100" }
  }[var.environment]
}

# --- Data -------------------------------------------------------------------

# On-demand: no traffic, no request charge. Provisioned capacity is cheaper
# only for steady, well-known traffic.
resource "aws_dynamodb_table" "orders" {
  name         = "${local.id}-orders"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "id"

  attribute {
    name = "id"
    type = "S"
  }

  # Items with an old enough expires_at are deleted at no charge.
  ttl {
    attribute_name = "expires_at"
    enabled        = true
  }

  # Continuous backups are billed per GB stored: prod only.
  point_in_time_recovery {
    enabled = var.environment == "prod"
  }
}

# --- Function ---------------------------------------------------------------

data "archive_file" "api" {
  type        = "zip"
  source_dir  = "${path.module}/src"
  output_path = "${path.module}/.build/api.zip"
}

# Created here so it has a retention: the group Lambda makes on its own keeps
# the logs forever.
resource "aws_cloudwatch_log_group" "api" {
  name              = "/aws/lambda/${local.id}"
  retention_in_days = local.size.log_days
}

resource "aws_iam_role" "api" {
  name = local.id
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "lambda.amazonaws.com" }
    }]
  })
}

# No dynamodb:Scan: it reads (and bills) the whole table on every call.
resource "aws_iam_role_policy" "api" {
  name = "api"
  role = aws_iam_role.api.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:PutItem"]
        Resource = aws_dynamodb_table.orders.arn
      },
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.api.arn}:*"
      },
    ]
  })
}

resource "aws_lambda_function" "api" {
  function_name    = local.id
  role             = aws_iam_role.api.arn
  runtime          = "nodejs24.x"
  handler          = "index.handler"
  filename         = data.archive_file.api.output_path
  source_code_hash = data.archive_file.api.output_base64sha256

  # ARM costs less per GB-second than x86. Native dependencies must be built
  # for arm64.
  architectures = ["arm64"]

  # Memory also sets the CPU: more of it can cost the same if the function ends
  # sooner. Measure before changing it.
  memory_size = local.size.memory_mb

  # Short, so a call that hangs isn't billed for minutes.
  timeout = 10

  environment {
    variables = { TABLE = aws_dynamodb_table.orders.name }
  }

  depends_on = [aws_cloudwatch_log_group.api]
}

# --- API --------------------------------------------------------------------

# An HTTP API costs less per request than a REST API. A REST API is only needed
# for usage plans, request validation or its own cache.
resource "aws_apigatewayv2_api" "api" {
  name          = local.id
  protocol_type = "HTTP"
}

resource "aws_apigatewayv2_integration" "api" {
  api_id                 = aws_apigatewayv2_api.api.id
  integration_type       = "AWS_PROXY"
  integration_uri        = aws_lambda_function.api.invoke_arn
  payload_format_version = "2.0"
}

# Anyone can call these routes: add an authorizer before storing real data.
resource "aws_apigatewayv2_route" "api" {
  for_each  = toset(["GET /orders/{id}", "POST /orders"])
  api_id    = aws_apigatewayv2_api.api.id
  route_key = each.value
  target    = "integrations/${aws_apigatewayv2_integration.api.id}"
}

resource "aws_apigatewayv2_stage" "api" {
  api_id      = aws_apigatewayv2_api.api.id
  name        = "$default"
  auto_deploy = true

  # Also caps the bill: a loop or an attack gets 429s, not Lambda time.
  default_route_settings {
    throttling_rate_limit  = local.size.max_rps
    throttling_burst_limit = local.size.max_rps * 2
  }
}

resource "aws_lambda_permission" "api" {
  statement_id  = "AllowHttpApi"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.api.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.api.execution_arn}/*/*"
}

# --- Budget -----------------------------------------------------------------

# An alert, not a limit: AWS keeps running and billing past it. The Project tag
# must be active as a cost allocation tag for the filter to match.
resource "aws_budgets_budget" "monthly" {
  count        = var.budget_email == "" ? 0 : 1
  name         = "${local.id}-monthly"
  budget_type  = "COST"
  limit_amount = local.size.budget_usd
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  cost_filter {
    name   = "TagKeyValue"
    values = [format("user:Project$%s", var.name)]
  }

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 100
    threshold_type             = "PERCENTAGE"
    notification_type          = "FORECASTED"
    subscriber_email_addresses = [var.budget_email]
  }
}

output "url" {
  value = aws_apigatewayv2_api.api.api_endpoint
}
