terraform {
  required_version = ">= 1.5"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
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
  default     = "shop-web"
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

variable "image" {
  type        = string
  default     = "public.ecr.aws/nginx/nginx:stable"
  description = "Container image, built for arm64, that answers GET / on port 80."
}

locals {
  id   = "${var.name}-${var.environment}"
  prod = var.environment == "prod"
  size = {
    dev = {
      cpu         = 256
      memory      = 512
      min_tasks   = 1
      max_tasks   = 2
      log_days    = 7
      db_class    = "db.t4g.micro"
      db_gb       = 20
      db_max_gb   = 50
      backup_days = 1
      budget_usd  = "60"
    }
    prod = {
      cpu         = 512
      memory      = 1024
      min_tasks   = 2
      max_tasks   = 6
      log_days    = 30
      db_class    = "db.t4g.medium"
      db_gb       = 50
      db_max_gb   = 200
      backup_days = 14
      budget_usd  = "300"
    }
  }[var.environment]
}

data "aws_availability_zones" "available" {
  state = "available"
}

# --- Network ----------------------------------------------------------------

# No NAT gateway: the tasks have a public IP and a security group that only
# lets the load balancer in. A NAT gateway per zone is a fixed charge, plus one
# per GB. Add one only if your rules forbid public IPs on the tasks.
resource "aws_vpc" "main" {
  cidr_block           = "10.0.0.0/16"
  enable_dns_hostnames = true
}

resource "aws_internet_gateway" "main" {
  vpc_id = aws_vpc.main.id
}

resource "aws_subnet" "public" {
  count             = 2
  vpc_id            = aws_vpc.main.id
  cidr_block        = cidrsubnet(aws_vpc.main.cidr_block, 8, count.index)
  availability_zone = data.aws_availability_zones.available.names[count.index]
}

# No route to the internet: only the database is here.
resource "aws_subnet" "private" {
  count             = 2
  vpc_id            = aws_vpc.main.id
  cidr_block        = cidrsubnet(aws_vpc.main.cidr_block, 8, count.index + 10)
  availability_zone = data.aws_availability_zones.available.names[count.index]
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.main.id
  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.main.id
  }
}

resource "aws_route_table_association" "public" {
  count          = 2
  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.public.id
}

resource "aws_security_group" "lb" {
  name   = "${local.id}-lb"
  vpc_id = aws_vpc.main.id
  ingress {
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_security_group" "app" {
  name   = "${local.id}-app"
  vpc_id = aws_vpc.main.id
  ingress {
    from_port       = 80
    to_port         = 80
    protocol        = "tcp"
    security_groups = [aws_security_group.lb.id]
  }
  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_security_group" "db" {
  name   = "${local.id}-db"
  vpc_id = aws_vpc.main.id
  ingress {
    from_port       = 5432
    to_port         = 5432
    protocol        = "tcp"
    security_groups = [aws_security_group.app.id]
  }
}

# --- Load balancer ----------------------------------------------------------

resource "aws_lb" "app" {
  name               = local.id
  load_balancer_type = "application"
  security_groups    = [aws_security_group.lb.id]
  subnets            = aws_subnet.public[*].id
}

resource "aws_lb_target_group" "app" {
  name        = local.id
  port        = 80
  protocol    = "HTTP"
  target_type = "ip"
  vpc_id      = aws_vpc.main.id

  # The default (300 s) keeps the old tasks running, and billed, for five more
  # minutes on every deploy.
  deregistration_delay = 30
}

# Plain HTTP so it works without a domain. Before real users: an ACM
# certificate (free), an HTTPS listener and a redirect here.
resource "aws_lb_listener" "http" {
  load_balancer_arn = aws_lb.app.arn
  port              = 80
  protocol          = "HTTP"
  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app.arn
  }
}

# --- Containers -------------------------------------------------------------

resource "aws_cloudwatch_log_group" "app" {
  name              = "/ecs/${local.id}"
  retention_in_days = local.size.log_days
}

resource "aws_iam_role" "execution" {
  name = "${local.id}-execution"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ecs-tasks.amazonaws.com" }
    }]
  })
}

resource "aws_iam_role_policy" "execution" {
  name = "start-task"
  role = aws_iam_role.execution.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.app.arn}:*"
      },
      {
        Effect   = "Allow"
        Action   = "secretsmanager:GetSecretValue"
        Resource = aws_db_instance.main.master_user_secret[0].secret_arn
      },
    ]
  })
}

# Container Insights is off (the default): its metrics are billed as custom
# metrics.
resource "aws_ecs_cluster" "main" {
  name = local.id
}

resource "aws_ecs_cluster_capacity_providers" "main" {
  cluster_name       = aws_ecs_cluster.main.name
  capacity_providers = ["FARGATE", "FARGATE_SPOT"]
}

resource "aws_ecs_task_definition" "app" {
  family                   = local.id
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = local.size.cpu
  memory                   = local.size.memory
  execution_role_arn       = aws_iam_role.execution.arn

  # ARM costs less per vCPU and GB than x86. The image must be built for arm64.
  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "ARM64"
  }

  container_definitions = jsonencode([{
    name         = "app"
    image        = var.image
    essential    = true
    portMappings = [{ containerPort = 80 }]
    environment = [
      { name = "DB_HOST", value = aws_db_instance.main.address },
      { name = "DB_NAME", value = aws_db_instance.main.db_name },
    ]
    # A JSON with the username and the password.
    secrets = [{ name = "DB_CREDENTIALS", valueFrom = aws_db_instance.main.master_user_secret[0].secret_arn }]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.app.name
        awslogs-region        = var.region
        awslogs-stream-prefix = "app"
      }
    }
  }])
}

resource "aws_ecs_service" "app" {
  name            = "app"
  cluster         = aws_ecs_cluster.main.id
  task_definition = aws_ecs_task_definition.app.arn
  desired_count   = local.size.min_tasks

  # Spot is much cheaper, but AWS can stop a task with two minutes' notice:
  # fine for dev, not for the tasks prod can't lose.
  capacity_provider_strategy {
    capacity_provider = local.prod ? "FARGATE" : "FARGATE_SPOT"
    weight            = 1
  }

  network_configuration {
    subnets          = aws_subnet.public[*].id
    security_groups  = [aws_security_group.app.id]
    assign_public_ip = true
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.app.arn
    container_name   = "app"
    container_port   = 80
  }

  # The autoscaling below changes it.
  lifecycle {
    ignore_changes = [desired_count]
  }

  depends_on = [aws_lb_listener.http, aws_ecs_cluster_capacity_providers.main]
}

# Paying for the peak only during the peak.
resource "aws_appautoscaling_target" "app" {
  service_namespace  = "ecs"
  resource_id        = "service/${aws_ecs_cluster.main.name}/${aws_ecs_service.app.name}"
  scalable_dimension = "ecs:service:DesiredCount"
  min_capacity       = local.size.min_tasks
  max_capacity       = local.size.max_tasks

  # The dev schedule below changes them.
  lifecycle {
    ignore_changes = [min_capacity, max_capacity]
  }
}

resource "aws_appautoscaling_policy" "cpu" {
  name               = "cpu"
  policy_type        = "TargetTrackingScaling"
  service_namespace  = aws_appautoscaling_target.app.service_namespace
  resource_id        = aws_appautoscaling_target.app.resource_id
  scalable_dimension = aws_appautoscaling_target.app.scalable_dimension
  target_tracking_scaling_policy_configuration {
    target_value = 60
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
  }
}

# --- Database ---------------------------------------------------------------

resource "aws_db_subnet_group" "main" {
  name       = local.id
  subnet_ids = aws_subnet.private[*].id
}

resource "aws_db_instance" "main" {
  identifier     = local.id
  engine         = "postgres"
  engine_version = "17"
  db_name        = "app"

  # Graviton (t4g): cheaper than the same size on x86, with nothing to port,
  # because AWS runs the engine.
  instance_class = local.size.db_class

  # gp3 includes 3000 IOPS. Start small: the storage grows on its own up to the
  # maximum, and it can't be shrunk.
  storage_type          = "gp3"
  allocated_storage     = local.size.db_gb
  max_allocated_storage = local.size.db_max_gb
  storage_encrypted     = true

  # A standby in another zone doubles the price: prod only.
  multi_az = local.prod

  # Backups are free up to the size of the database.
  backup_retention_period = local.size.backup_days

  # RDS keeps the password in Secrets Manager, billed per secret.
  username                    = "app"
  manage_master_user_password = true

  db_subnet_group_name      = aws_db_subnet_group.main.name
  vpc_security_group_ids    = [aws_security_group.db.id]
  deletion_protection       = local.prod
  skip_final_snapshot       = !local.prod
  final_snapshot_identifier = local.prod ? "${local.id}-final" : null
}

# --- dev sleeps nights and weekends -----------------------------------------

# On from 9:00 to 18:00 UTC, Monday to Friday: about 195 of the 730 hours of a
# month. The load balancer and the storage are billed all the time.
locals {
  on  = "cron(0 9 ? * MON-FRI *)"
  off = "cron(0 18 ? * MON-FRI *)"
}

resource "aws_appautoscaling_scheduled_action" "app" {
  for_each = local.prod ? {} : {
    on  = { schedule = local.on, min = local.size.min_tasks, max = local.size.max_tasks }
    off = { schedule = local.off, min = 0, max = 0 }
  }
  name               = each.key
  service_namespace  = aws_appautoscaling_target.app.service_namespace
  resource_id        = aws_appautoscaling_target.app.resource_id
  scalable_dimension = aws_appautoscaling_target.app.scalable_dimension
  schedule           = each.value.schedule
  scalable_target_action {
    min_capacity = each.value.min
    max_capacity = each.value.max
  }
}

resource "aws_iam_role" "scheduler" {
  count = local.prod ? 0 : 1
  name  = "${local.id}-scheduler"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "scheduler.amazonaws.com" }
    }]
  })
}

resource "aws_iam_role_policy" "scheduler" {
  count = local.prod ? 0 : 1
  name  = "start-stop-db"
  role  = aws_iam_role.scheduler[0].id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["rds:StartDBInstance", "rds:StopDBInstance"]
      Resource = aws_db_instance.main.arn
    }]
  })
}

resource "aws_scheduler_schedule" "db" {
  for_each = local.prod ? {} : {
    startDBInstance = local.on
    stopDBInstance  = local.off
  }
  name                = "${local.id}-${each.key}"
  schedule_expression = each.value
  flexible_time_window {
    mode = "OFF"
  }
  target {
    arn      = "arn:aws:scheduler:::aws-sdk:rds:${each.key}"
    role_arn = aws_iam_role.scheduler[0].arn
    input    = jsonencode({ DbInstanceIdentifier = aws_db_instance.main.identifier })
  }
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
  value = "http://${aws_lb.app.dns_name}"
}
