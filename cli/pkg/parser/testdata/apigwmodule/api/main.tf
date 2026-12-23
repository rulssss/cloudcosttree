variable "name" { type = string }
variable "memory" { type = number }

resource "aws_lambda_function" "fn" {
  function_name = "fn-${var.name}"
  role          = "arn:aws:iam::123456789012:role/r"
  runtime       = "python3.12"
  handler       = "h.h"
  s3_bucket     = "code"
  s3_key        = "f.zip"
  memory_size   = var.memory
}

resource "aws_apigatewayv2_api" "api" {
  name          = "api-${var.name}"
  protocol_type = "HTTP"
}

resource "aws_apigatewayv2_integration" "ig" {
  api_id                 = aws_apigatewayv2_api.api.id
  integration_type       = "AWS_PROXY"
  integration_uri        = aws_lambda_function.fn.invoke_arn
  payload_format_version = "2.0"
}

resource "aws_apigatewayv2_route" "r" {
  api_id             = aws_apigatewayv2_api.api.id
  route_key          = "$default"
  target             = "integrations/${aws_apigatewayv2_integration.ig.id}"
  authorization_type = var.name == "big" ? "AWS_IAM" : "NONE"
}

resource "aws_lambda_permission" "p" {
  statement_id  = "apigw"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.fn.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.api.execution_arn}/*/*"
}
