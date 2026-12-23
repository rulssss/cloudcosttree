provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

resource "aws_ecs_task_definition" "api" {
  family                   = "api"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 1024
  memory                   = 2048
  container_definitions    = jsonencode([{ name = "api", image = "nginx", essential = true }])
}

resource "aws_ecs_task_definition" "worker" {
  family                   = "worker"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 512
  memory                   = 1024
  container_definitions    = jsonencode([{ name = "worker", image = "nginx", essential = true }])
}

variable "env" {
  type    = string
  default = "prod"
}

resource "aws_ecs_service" "svc" {
  for_each        = var.env == "prod" ? { api = aws_ecs_task_definition.api.arn, worker = aws_ecs_task_definition.worker.arn } : { api = aws_ecs_task_definition.worker.arn, worker = aws_ecs_task_definition.api.arn }
  name            = each.key
  task_definition = each.value
  desired_count   = 2
  launch_type     = "FARGATE"
  network_configuration { subnets = ["subnet-123"] }
}
