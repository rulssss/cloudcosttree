locals {
  apps = {
    api    = { cpu = 1024, memory = 2048 }
    worker = { cpu = 512, memory = 1024 }
  }
}

resource "aws_ecs_task_definition" "app" {
  for_each                 = local.apps
  family                   = "inner-${each.key}"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = each.value.cpu
  memory                   = each.value.memory
  container_definitions    = jsonencode([{ name = each.key, image = "nginx", essential = true }])
}

resource "aws_ecs_service" "svc" {
  for_each        = aws_ecs_task_definition.app
  name            = "inner-${each.key}"
  task_definition = each.value.arn
  desired_count   = 1
  launch_type     = "FARGATE"
  network_configuration { subnets = ["subnet-123"] }
}
