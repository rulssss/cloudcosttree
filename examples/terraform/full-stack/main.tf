# Self-contained example covering the broad set of resource types
# CloudCostTree's parser/pricing/tree packages understand — no external
# modules and no data sources beyond the provider itself, so it needs
# nothing more than plain read/plan AWS credentials to evaluate (no
# ec2:DescribeAvailabilityZones or similar extras).
#
# Intentionally NOT applied: this is used with `cloudcosttree analyze
# examples/terraform/full-stack/main.tf`, which only needs a plan, never a
# real deployment.

provider "aws" {
  region = "us-east-1"

  # Applies to every resource below via Terraform's own "tags_all" computed
  # attribute (see pkg/parser.getTags) -- satisfies policies.yaml's
  # "Required tags" policy without hand-editing every resource block.
  default_tags {
    tags = {
      Environment = "demo"
      Owner       = "cloudcosttree"
    }
  }
}

resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
  tags = {
    Name = "cloudcosttree-demo"
  }
}

resource "aws_subnet" "public" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.1.0/24"
  availability_zone = "us-east-1a"
}

resource "aws_subnet" "private" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.2.0/24"
  availability_zone = "us-east-1b"
}

resource "aws_security_group" "web" {
  name   = "cloudcosttree-demo-web"
  vpc_id = aws_vpc.main.id

  ingress {
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_instance" "web" {
  ami                    = "ami-0c101f26f147fa7fd"
  instance_type          = "t3.medium"
  subnet_id              = aws_subnet.public.id
  vpc_security_group_ids = [aws_security_group.web.id]

  root_block_device {
    volume_size = 30
    volume_type = "gp3"
  }

  tags = {
    Name = "cloudcosttree-demo-web"
  }
}

resource "aws_ebs_volume" "data" {
  availability_zone = "us-east-1a"
  size              = 100
  type              = "gp3"
}

resource "aws_s3_bucket" "assets" {
  bucket = "cloudcosttree-demo-assets"
}

resource "aws_db_instance" "primary" {
  identifier             = "cloudcosttree-demo-db"
  engine                 = "postgres"
  instance_class         = "db.t3.medium"
  allocated_storage      = 50
  storage_type           = "gp3"
  multi_az               = true
  backup_retention_period = 7
  username               = "app"
  password               = "changeme-in-a-real-deploy"
  skip_final_snapshot    = true
}

resource "aws_dynamodb_table" "sessions" {
  name         = "cloudcosttree-demo-sessions"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "id"

  attribute {
    name = "id"
    type = "S"
  }
}

resource "aws_iam_role" "lambda_exec" {
  name = "cloudcosttree-demo-lambda-exec"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action    = "sts:AssumeRole"
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
    }]
  })
}

resource "aws_lambda_function" "api" {
  function_name = "cloudcosttree-demo-api"
  role          = aws_iam_role.lambda_exec.arn
  runtime       = "python3.12"
  handler       = "app.handler"
  memory_size   = 512
  timeout       = 10
  filename      = "lambda.zip"
}

resource "aws_lb" "app" {
  name               = "cloudcosttree-demo-alb"
  load_balancer_type = "application"
  subnets            = [aws_subnet.public.id, aws_subnet.private.id]
}

resource "aws_nat_gateway" "main" {
  subnet_id     = aws_subnet.public.id
  allocation_id = "eipalloc-demo"
}

resource "aws_elasticache_cluster" "cache" {
  cluster_id      = "cloudcosttree-demo-cache"
  engine          = "redis"
  node_type       = "cache.t3.medium"
  num_cache_nodes = 1
}

resource "aws_efs_file_system" "shared" {
  creation_token = "cloudcosttree-demo-efs"
}

resource "aws_cloudfront_distribution" "cdn" {
  enabled = true

  origin {
    domain_name = aws_s3_bucket.assets.bucket_regional_domain_name
    origin_id   = "assets"
  }

  default_cache_behavior {
    target_origin_id       = "assets"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = true
  }
}
