# Payments API, staging: the same shape as production, smaller and
# single-AZ. Example for `cloudcosttree org report` -- never applied.

provider "aws" {
  region = "us-east-1"
  default_tags {
    tags = {
      team        = "payments"
      environment = "staging"
      service     = "payments-api"
    }
  }
}

resource "aws_lb" "api" {
  name               = "payments-api-stg"
  load_balancer_type = "application"
  subnets            = ["subnet-0a1b2c3d4e5f60001"]
}

resource "aws_launch_template" "api" {
  name_prefix   = "payments-api-stg-"
  image_id      = "ami-0abcdef1234567890"
  instance_type = "t3.medium"
}

resource "aws_autoscaling_group" "api" {
  name                = "payments-api-stg"
  min_size            = 2
  max_size            = 4
  desired_capacity    = 2
  vpc_zone_identifier = ["subnet-0a1b2c3d4e5f60021", "subnet-0a1b2c3d4e5f60022"]

  launch_template {
    id      = aws_launch_template.api.id
    version = "$Latest"
  }
}

resource "aws_db_instance" "ledger" {
  identifier        = "payments-ledger-stg"
  engine            = "postgres"
  engine_version    = "16.4"
  instance_class    = "db.m6g.large"
  allocated_storage = 100
  storage_type      = "gp3"
  multi_az          = false
  username          = "ledger"
  manage_master_user_password = true
}

resource "aws_elasticache_replication_group" "sessions" {
  replication_group_id = "payments-sessions-stg"
  description          = "Session cache (staging)"
  engine               = "redis"
  engine_version       = "7.1"
  node_type            = "cache.t4g.medium"
  num_cache_clusters   = 1
}
