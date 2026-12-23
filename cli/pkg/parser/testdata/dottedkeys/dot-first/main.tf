provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

locals {
  shards = { "a.b" = 2, "c.d" = 8 }
  types  = { "a.b" = "t3.micro", "c.d" = "m5.4xlarge" }
  dbcls  = { "a.b" = "db.t3.micro", "c.d" = "db.r5.4xlarge" }
}

# 1 kinesis stream + consumer
resource "aws_kinesis_stream" "s" {
  for_each    = local.shards
  name        = "s-${replace(each.key, ".", "-")}"
  shard_count = each.value
}
resource "aws_kinesis_stream_consumer" "c" {
  name       = "c"
  stream_arn = aws_kinesis_stream.s["a.b"].arn
}

# 2 launch template + ASG
resource "aws_launch_template" "lt" {
  for_each      = local.types
  name          = "lt-${replace(each.key, ".", "-")}"
  image_id      = "ami-12345678"
  instance_type = each.value
}
resource "aws_autoscaling_group" "asg" {
  name               = "asg"
  min_size           = 2
  max_size           = 2
  desired_capacity   = 2
  availability_zones = ["us-east-1a"]
  launch_template {
    id      = aws_launch_template.lt["a.b"].id
    version = "$Latest"
  }
}

# 3 instance + EIP association
resource "aws_instance" "i" {
  for_each      = local.types
  ami           = "ami-12345678"
  instance_type = each.value
}
resource "aws_eip" "e" { domain = "vpc" }
resource "aws_eip_association" "ea" {
  instance_id   = aws_instance.i["a.b"].id
  allocation_id = aws_eip.e.id
}

# 4 client VPN endpoint + associations
resource "aws_ec2_client_vpn_endpoint" "vpn" {
  for_each               = local.shards
  server_certificate_arn = "arn:aws:acm:us-east-1:123456789012:certificate/x"
  client_cidr_block      = "10.${each.value}.0.0/16"
  authentication_options {
    type                       = "certificate-authentication"
    root_certificate_chain_arn = "arn:aws:acm:us-east-1:123456789012:certificate/y"
  }
  connection_log_options { enabled = false }
}
resource "aws_ec2_client_vpn_network_association" "na" {
  count                  = 3
  client_vpn_endpoint_id = aws_ec2_client_vpn_endpoint.vpn["a.b"].id
  subnet_id              = "subnet-${count.index}"
}

# 5 RDS source + replica
resource "aws_db_instance" "src" {
  for_each            = local.dbcls
  identifier          = "src-${replace(each.key, ".", "-")}"
  engine              = "postgres"
  instance_class      = each.value
  allocated_storage   = 100
  storage_type        = "io1"
  iops                = 3000
  username            = "u"
  password            = "passwordpassword"
  skip_final_snapshot = true
}
resource "aws_db_instance" "replica" {
  identifier          = "replica"
  replicate_source_db = aws_db_instance.src["a.b"].identifier
  instance_class      = "db.t3.micro"
  skip_final_snapshot = true
}

# 6 Aurora cluster + instance
resource "aws_rds_cluster" "cl" {
  for_each            = local.dbcls
  cluster_identifier  = "cl-${replace(each.key, ".", "-")}"
  engine              = each.key == "c.d" ? "aurora-postgresql" : "aurora-mysql"
  storage_type        = each.key == "c.d" ? "aurora-iopt1" : ""
  master_username     = "u"
  master_password     = "passwordpassword"
  skip_final_snapshot = true
}
resource "aws_rds_cluster_instance" "ci" {
  cluster_identifier = aws_rds_cluster.cl["a.b"].id
  instance_class     = "db.r6g.large"
  engine             = aws_rds_cluster.cl["a.b"].engine
}

# 7 RDS proxy + target
resource "aws_db_proxy" "px" {
  for_each       = local.dbcls
  name           = "px-${replace(each.key, ".", "-")}"
  engine_family  = "POSTGRESQL"
  role_arn       = "arn:aws:iam::123456789012:role/r"
  vpc_subnet_ids = ["subnet-1"]
  auth {
    auth_scheme = "SECRETS"
    secret_arn  = "arn:aws:secretsmanager:us-east-1:123456789012:secret:s"
  }
}
resource "aws_db_proxy_default_target_group" "tg" {
  db_proxy_name = aws_db_proxy.px["a.b"].name
}
resource "aws_db_proxy_target" "t" {
  db_proxy_name          = aws_db_proxy.px["a.b"].name
  target_group_name      = aws_db_proxy_default_target_group.tg.name
  db_instance_identifier = aws_db_instance.src["a.b"].identifier
}

# 8 Amplify + WAF association
resource "aws_amplify_app" "site" {
  for_each = local.types
  name     = "site-${replace(each.key, ".", "-")}"
}
resource "aws_wafv2_web_acl" "acl" {
  name  = "acl"
  scope = "REGIONAL"
  default_action {
    allow {}
  }
  visibility_config {
    cloudwatch_metrics_enabled = false
    metric_name                = "acl"
    sampled_requests_enabled   = false
  }
}
resource "aws_wafv2_web_acl_association" "wa" {
  resource_arn = aws_amplify_app.site["a.b"].arn
  web_acl_arn  = aws_wafv2_web_acl.acl.arn
}

# 9 Cloud Map + ECS service registries
resource "aws_service_discovery_private_dns_namespace" "ns" {
  name = "x.local"
  vpc  = "vpc-123"
}
resource "aws_service_discovery_service" "sd" {
  for_each = local.shards
  name     = "sd-${replace(each.key, ".", "-")}"
  dns_config {
    namespace_id = aws_service_discovery_private_dns_namespace.ns.id
    dns_records {
      ttl  = 10
      type = "A"
    }
  }
}
resource "aws_ecs_service" "svc" {
  name            = "svc"
  task_definition = "arn:aws:ecs:us-east-1:123456789012:task-definition/x:1"
  desired_count   = 5
  launch_type     = "FARGATE"
  network_configuration { subnets = ["subnet-1"] }
  service_registries {
    registry_arn = aws_service_discovery_service.sd["a.b"].arn
  }
}

# 10 API Gateway REST + Lambda proxy
resource "aws_lambda_function" "fn" {
  for_each      = local.shards
  function_name = "fn-${replace(each.key, ".", "-")}"
  role          = "arn:aws:iam::123456789012:role/r"
  runtime       = "python3.12"
  handler       = "h.h"
  s3_bucket     = "code"
  s3_key        = "f.zip"
  memory_size   = each.value * 256
}
resource "aws_api_gateway_rest_api" "api" {
  for_each = local.shards
  name     = "api-${replace(each.key, ".", "-")}"
}
resource "aws_api_gateway_resource" "r" {
  rest_api_id = aws_api_gateway_rest_api.api["a.b"].id
  parent_id   = aws_api_gateway_rest_api.api["a.b"].root_resource_id
  path_part   = "{proxy+}"
}
resource "aws_api_gateway_method" "m" {
  rest_api_id   = aws_api_gateway_rest_api.api["a.b"].id
  resource_id   = aws_api_gateway_resource.r.id
  http_method   = "ANY"
  authorization = "NONE"
}
resource "aws_api_gateway_integration" "ig" {
  rest_api_id             = aws_api_gateway_rest_api.api["a.b"].id
  resource_id             = aws_api_gateway_resource.r.id
  http_method             = aws_api_gateway_method.m.http_method
  integration_http_method = "POST"
  type                    = "AWS_PROXY"
  uri                     = aws_lambda_function.fn["a.b"].invoke_arn
}
resource "aws_lambda_permission" "p" {
  statement_id  = "apigw"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.fn["a.b"].function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_api_gateway_rest_api.api["a.b"].execution_arn}/*/*"
}

# 11 LB + listener, route table association
resource "aws_lb" "lb" {
  for_each           = local.shards
  name               = "lb-${replace(each.key, ".", "-")}"
  load_balancer_type = "application"
  subnets            = ["subnet-1", "subnet-2"]
}
resource "aws_lb_listener" "l" {
  load_balancer_arn = aws_lb.lb["a.b"].arn
  port              = 80
  default_action {
    type = "fixed-response"
    fixed_response {
      content_type = "text/plain"
      status_code  = "200"
    }
  }
}
