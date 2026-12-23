variable "task_definition" { type = string }
resource "aws_ecs_service" "svc" {
  name            = "svc"
  task_definition = var.task_definition
  desired_count   = 2
  launch_type     = "FARGATE"
  network_configuration { subnets = ["subnet-123"] }
}
