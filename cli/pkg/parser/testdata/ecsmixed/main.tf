provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

# Every task definition allows both EC2 and FARGATE (1024 cpu / 2048 MiB);
# only the service says where it runs.
resource "aws_ecs_task_definition" "fargate" {
  family                   = "fargate"
  requires_compatibilities = ["EC2", "FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 1024
  memory                   = 2048
  container_definitions    = jsonencode([{ name = "fargate", image = "nginx", essential = true }])
}
resource "aws_ecs_task_definition" "ec2" {
  family                   = "ec2"
  requires_compatibilities = ["EC2", "FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 1024
  memory                   = 2048
  container_definitions    = jsonencode([{ name = "ec2", image = "nginx", essential = true }])
}
resource "aws_ecs_task_definition" "none" {
  family                   = "none"
  requires_compatibilities = ["EC2", "FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 1024
  memory                   = 2048
  container_definitions    = jsonencode([{ name = "none", image = "nginx", essential = true }])
}
resource "aws_ecs_task_definition" "spot" {
  family                   = "spot"
  requires_compatibilities = ["EC2", "FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 1024
  memory                   = 2048
  container_definitions    = jsonencode([{ name = "spot", image = "nginx", essential = true }])
}
resource "aws_ecs_task_definition" "custom" {
  family                   = "custom"
  requires_compatibilities = ["EC2", "FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 1024
  memory                   = 2048
  container_definitions    = jsonencode([{ name = "custom", image = "nginx", essential = true }])
}
resource "aws_ecs_service" "fargate" {
  name            = "fargate"
  task_definition = aws_ecs_task_definition.fargate.arn
  desired_count   = 2
  launch_type     = "FARGATE"
  network_configuration { subnets = ["subnet-123"] }
}

resource "aws_ecs_service" "ec2" {
  name            = "ec2"
  task_definition = aws_ecs_task_definition.ec2.arn
  desired_count   = 2
  launch_type     = "EC2"
  network_configuration { subnets = ["subnet-123"] }
}

# No launch_type and no strategy: the cluster's default capacity provider
# decides, which the configuration doesn't show.
resource "aws_ecs_service" "none" {
  name            = "none"
  task_definition = aws_ecs_task_definition.none.arn
  desired_count   = 2
  network_configuration { subnets = ["subnet-123"] }
}

resource "aws_ecs_service" "spot" {
  name            = "spot"
  task_definition = aws_ecs_task_definition.spot.arn
  desired_count   = 2
  network_configuration { subnets = ["subnet-123"] }
  capacity_provider_strategy {
    capacity_provider = "FARGATE"
    base              = 1
    weight            = 1
  }
  capacity_provider_strategy {
    capacity_provider = "FARGATE_SPOT"
    weight            = 1
  }
}

# An EC2 Auto Scaling capacity provider next to Fargate: the split isn't known.
resource "aws_ecs_service" "custom" {
  name            = "custom"
  task_definition = aws_ecs_task_definition.custom.arn
  desired_count   = 2
  network_configuration { subnets = ["subnet-123"] }
  capacity_provider_strategy {
    capacity_provider = "FARGATE"
    weight            = 1
  }
  capacity_provider_strategy {
    capacity_provider = "my-ec2-capacity-provider"
    weight            = 1
  }
}
