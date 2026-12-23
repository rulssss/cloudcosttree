provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

locals {
  apps = {
    api    = { cpu = 1024, memory = 2048 }
    worker = { cpu = 512, memory = 1024 }
  }
}

resource "aws_ecs_task_definition" "app" {
  for_each                 = local.apps
  family                   = each.key
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = each.value.cpu
  memory                   = each.value.memory
  container_definitions    = jsonencode([{ name = each.key, image = "nginx", essential = true }])
}

resource "aws_ecs_service" "svc" {
  for_each        = { for k, td in aws_ecs_task_definition.app : "svc-${k}" => td.arn }
  name            = each.key
  task_definition = each.value
  desired_count   = 2
  launch_type     = "FARGATE"
  network_configuration { subnets = ["subnet-123"] }
}