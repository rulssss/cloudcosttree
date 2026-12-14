# Payments API, production: an Auto Scaling group behind an ALB, Postgres (Multi-AZ) and
# a Redis cache. Example for `cloudcosttree org report` -- never applied.

provider "aws" {
  region = "us-east-1"
  default_tags {
    tags = {
      team        = "payments"
      environment = "prod"
      service     = "payments-api"
    }
  }
}

resource "aws_vpc" "main" {
  cidr_block = "10.10.0.0/16"
}

resource "aws_subnet" "public_a" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.10.1.0/24"
  availability_zone = "us-east-1a"
}

resource "aws_subnet" "private_a" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.10.11.0/24"
  availability_zone = "us-east-1a"
}

resource "aws_subnet" "private_b" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.10.12.0/24"
  availability_zone = "us-east-1b"
}

resource "aws_eip" "nat" {
  domain = "vpc"
}

resource "aws_nat_gateway" "main" {
  allocation_id = aws_eip.nat.id
  subnet_id     = aws_subnet.public_a.id
}

resource "aws_lb" "api" {
  name               = "payments-api"
  load_balancer_type = "application"
  subnets            = [aws_subnet.public_a.id]
}

resource "aws_launch_template" "api" {
  name_prefix   = "payments-api-"
  image_id      = "ami-0abcdef1234567890"
  instance_type = "m6i.large"
}

resource "aws_autoscaling_group" "api" {
  name                = "payments-api"
  min_size            = 4
  max_size            = 8
  desired_capacity    = 4
  vpc_zone_identifier = ["subnet-0a1b2c3d4e5f60021", "subnet-0a1b2c3d4e5f60022"]

  launch_template {
    id      = aws_launch_template.api.id
    version = "$Latest"
  }
}

resource "aws_db_instance" "ledger" {
  identifier        = "payments-ledger"
  engine            = "postgres"
  engine_version    = "16.4"
  instance_class    = "db.r6g.xlarge"
  allocated_storage = 500
  storage_type      = "gp3"
  multi_az          = true
  username          = "ledger"
  manage_master_user_password = true
}

resource "aws_elasticache_replication_group" "sessions" {
  replication_group_id = "payments-sessions"
  description          = "Session and idempotency-key cache"
  engine               = "redis"
  engine_version       = "7.1"
  node_type            = "cache.r6g.large"
  num_cache_clusters   = 2
}
