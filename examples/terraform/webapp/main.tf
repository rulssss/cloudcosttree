# A deliberately un-optimized "typical prod webapp" stack — old-generation,
# oversized compute, gp2 everywhere, an orphaned EBS volume, no S3
# lifecycle rule, and a duplicate-sized non-prod database left always-on.
# Meant as a CloudCostTree what-if practice target, not a real deployment.

terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region = "us-east-1"

  # Cost-preview only: never touches a real AWS account.
  access_key                  = "demo"
  secret_key                  = "demo"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
}

locals {
  common_tags = {
    Project   = "webapp"
    ManagedBy = "terraform"
  }
}

# --- Web tier: 3x oversized, previous-generation instances ---

resource "aws_instance" "web" {
  count             = 3
  ami               = "ami-0c101f26f147fa7fd"
  instance_type     = "m4.large"
  availability_zone = "us-east-1a"

  root_block_device {
    volume_size = 100
    volume_type = "gp2"
  }

  tags = merge(local.common_tags, { Name = "webapp-web-${count.index}", Tier = "web", Environment = "prod" })
}

# --- App/worker tier: another oversized, previous-generation pair ---

resource "aws_instance" "app_worker" {
  count             = 2
  ami               = "ami-0c101f26f147fa7fd"
  instance_type     = "m5.large"
  availability_zone = "us-east-1a"

  root_block_device {
    volume_size = 200
    volume_type = "gp2"
  }

  tags = merge(local.common_tags, { Name = "webapp-worker-${count.index}", Tier = "worker", Environment = "prod" })
}

# --- A staging box left running 24/7, tagged non-prod ---

resource "aws_instance" "staging_box" {
  ami               = "ami-0c101f26f147fa7fd"
  instance_type     = "m5.2xlarge"
  availability_zone = "us-east-1a"

  root_block_device {
    volume_size = 100
    volume_type = "gp2"
  }

  tags = merge(local.common_tags, { Name = "webapp-staging", Tier = "web", Environment = "staging" })
}

# --- An EBS volume nobody attached to anything anymore ---

resource "aws_ebs_volume" "orphaned_data" {
  availability_zone = "us-east-1a"
  size              = 500
  type              = "gp3"

  tags = merge(local.common_tags, { Name = "webapp-old-data-migration-2023" })
}

# --- Primary database: oversized, previous-generation, Multi-AZ, gp2 ---

resource "aws_db_instance" "app_db" {
  identifier          = "webapp-db"
  engine              = "postgres"
  engine_version      = "15.7"
  instance_class      = "db.m5.xlarge"
  allocated_storage   = 500
  storage_type        = "gp2"
  multi_az            = false
  username            = "appuser"
  password            = "REPLACE_ME_use_a_secrets_manager_secret_in_real_use"
  skip_final_snapshot = true

  tags = merge(local.common_tags, { Environment = "prod" })
}

# --- Same-sized database, running 24/7 in "staging" ---

resource "aws_db_instance" "app_db_staging" {
  identifier          = "webapp-db-staging"
  engine              = "postgres"
  engine_version      = "15.7"
  instance_class      = "db.m5.xlarge"
  allocated_storage   = 500
  storage_type        = "gp2"
  multi_az            = false
  username            = "appuser"
  password            = "REPLACE_ME_use_a_secrets_manager_secret_in_real_use"
  skip_final_snapshot = true

  tags = merge(local.common_tags, { Environment = "staging" })
}

# --- In-memory cache, oversized for the workload ---

resource "aws_elasticache_cluster" "cache" {
  cluster_id      = "webapp-cache"
  engine          = "redis"
  node_type       = "cache.m5.xlarge"
  num_cache_nodes = 1

  tags = merge(local.common_tags, { Environment = "prod" })
}

# --- Object storage, no lifecycle rule at all ---

resource "aws_s3_bucket" "uploads" {
  bucket = "webapp-user-uploads-demo"
  tags   = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_s3_bucket" "backups" {
  bucket = "webapp-db-backups-demo"
  tags   = merge(local.common_tags, { Environment = "prod" })
}

# --- The parts of this stack that are already right-sized ---

resource "aws_instance" "bastion" {
  ami               = "ami-0c101f26f147fa7fd"
  instance_type     = "t3.small"
  availability_zone = "us-east-1a"

  root_block_device {
    volume_size = 20
    volume_type = "gp3"
  }

  tags = merge(local.common_tags, { Name = "webapp-bastion", Tier = "ops", Environment = "prod" })
}

resource "aws_dynamodb_table" "sessions" {
  name         = "webapp-sessions"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "session_id"

  attribute {
    name = "session_id"
    type = "S"
  }

  tags = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "web" {
  name              = "/webapp/web"
  retention_in_days = 30
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "worker" {
  name              = "/webapp/worker"
  retention_in_days = 30
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "app_db" {
  name              = "/webapp/rds"
  retention_in_days = 14
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "cache" {
  name              = "/webapp/cache"
  retention_in_days = 14
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "bastion" {
  name              = "/webapp/bastion"
  retention_in_days = 14
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "alb_access" {
  name              = "/webapp/alb-access"
  retention_in_days = 30
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_cloudwatch_log_group" "app_errors" {
  name              = "/webapp/app-errors"
  retention_in_days = 90
  tags              = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_dynamodb_table" "rate_limits" {
  name         = "webapp-rate-limits"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "client_id"

  attribute {
    name = "client_id"
    type = "S"
  }

  tags = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_dynamodb_table" "feature_flags" {
  name         = "webapp-feature-flags"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "flag_key"

  attribute {
    name = "flag_key"
    type = "S"
  }

  tags = merge(local.common_tags, { Environment = "prod" })
}

resource "aws_ebs_volume" "bastion_logs" {
  availability_zone = "us-east-1a"
  size              = 20
  type              = "gp3"

  tags = merge(local.common_tags, { Name = "webapp-bastion-logs", Environment = "prod" })
}
