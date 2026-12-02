# A single, deliberately complex, non-atomized "one big main.tf" stack —
# no modules, no Terragrunt — meant to exercise a broad cross-section of
# the AWS resource types CloudCostTree prices, as a real-world test of
# whether the tool works end-to-end on a genuinely complex plan.
#
# Not meant to be applied for real: provider auth is faked below purely so
# `terraform plan` can run locally with zero AWS credentials.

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

  access_key                  = "demo"
  secret_key                  = "demo"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
}

locals {
  common_tags = {
    Project   = "platform"
    ManagedBy = "terraform"
    Env       = "prod"
  }
}

# ============================================================
# Networking: VPC, subnets, gateways, endpoints, TGW, VPN
# ============================================================

resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
  tags       = merge(local.common_tags, { Name = "platform-vpc" })
}

resource "aws_subnet" "public_a" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.1.0/24"
  availability_zone = "us-east-1a"
  tags              = merge(local.common_tags, { Name = "public-a" })
}

resource "aws_subnet" "public_b" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.2.0/24"
  availability_zone = "us-east-1b"
  tags              = merge(local.common_tags, { Name = "public-b" })
}

resource "aws_subnet" "private_a" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.11.0/24"
  availability_zone = "us-east-1a"
  tags              = merge(local.common_tags, { Name = "private-a" })
}

resource "aws_subnet" "private_b" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.12.0/24"
  availability_zone = "us-east-1b"
  tags              = merge(local.common_tags, { Name = "private-b" })
}

resource "aws_subnet" "data_a" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.21.0/24"
  availability_zone = "us-east-1a"
  tags              = merge(local.common_tags, { Name = "data-a" })
}

resource "aws_subnet" "data_b" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.22.0/24"
  availability_zone = "us-east-1b"
  tags              = merge(local.common_tags, { Name = "data-b" })
}

resource "aws_internet_gateway" "main" {
  vpc_id = aws_vpc.main.id
  tags   = merge(local.common_tags, { Name = "platform-igw" })
}

resource "aws_eip" "nat_a" {
  domain = "vpc"
  tags   = merge(local.common_tags, { Name = "nat-eip-a" })
}

resource "aws_eip" "nat_b" {
  domain = "vpc"
  tags   = merge(local.common_tags, { Name = "nat-eip-b" })
}

resource "aws_nat_gateway" "a" {
  subnet_id     = aws_subnet.public_a.id
  allocation_id = aws_eip.nat_a.id
  tags          = merge(local.common_tags, { Name = "nat-a" })
}

resource "aws_nat_gateway" "b" {
  subnet_id     = aws_subnet.public_b.id
  allocation_id = aws_eip.nat_b.id
  tags          = merge(local.common_tags, { Name = "nat-b" })
}

resource "aws_security_group" "web" {
  name   = "platform-web"
  vpc_id = aws_vpc.main.id

  ingress {
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = local.common_tags
}

resource "aws_security_group" "data" {
  name   = "platform-data"
  vpc_id = aws_vpc.main.id

  ingress {
    from_port       = 5432
    to_port         = 5432
    protocol        = "tcp"
    security_groups = [aws_security_group.web.id]
  }

  tags = local.common_tags
}

resource "aws_vpc_endpoint" "s3" {
  vpc_id            = aws_vpc.main.id
  service_name      = "com.amazonaws.us-east-1.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = [aws_route_table.private.id]
  tags              = local.common_tags
}

resource "aws_vpc_endpoint" "secretsmanager" {
  vpc_id              = aws_vpc.main.id
  service_name        = "com.amazonaws.us-east-1.secretsmanager"
  vpc_endpoint_type   = "Interface"
  subnet_ids          = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  security_group_ids  = [aws_security_group.data.id]
  private_dns_enabled = true
  tags                = local.common_tags
}

resource "aws_vpc_endpoint" "ecr_api" {
  vpc_id              = aws_vpc.main.id
  service_name        = "com.amazonaws.us-east-1.ecr.api"
  vpc_endpoint_type   = "Interface"
  subnet_ids          = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  security_group_ids  = [aws_security_group.data.id]
  private_dns_enabled = true
  tags                = local.common_tags
}

resource "aws_route_table" "private" {
  vpc_id = aws_vpc.main.id
  tags   = merge(local.common_tags, { Name = "private-rt" })
}

resource "aws_ec2_transit_gateway" "main" {
  description = "platform-tgw"
  tags        = local.common_tags
}

resource "aws_ec2_transit_gateway_vpc_attachment" "main" {
  transit_gateway_id = aws_ec2_transit_gateway.main.id
  vpc_id             = aws_vpc.main.id
  subnet_ids         = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  tags               = local.common_tags
}

resource "aws_customer_gateway" "onprem" {
  bgp_asn    = 65000
  ip_address = "203.0.113.10"
  type       = "ipsec.1"
  tags       = local.common_tags
}

resource "aws_vpn_gateway" "main" {
  vpc_id = aws_vpc.main.id
  tags   = local.common_tags
}

resource "aws_vpn_connection" "onprem" {
  vpn_gateway_id      = aws_vpn_gateway.main.id
  customer_gateway_id = aws_customer_gateway.onprem.id
  type                = "ipsec.1"
  static_routes_only  = true
  tags                = local.common_tags
}

resource "aws_ec2_client_vpn_endpoint" "remote_access" {
  description            = "platform-client-vpn"
  server_certificate_arn = "arn:aws:acm:us-east-1:123456789012:certificate/demo"
  client_cidr_block       = "10.90.0.0/22"
  split_tunnel            = true

  authentication_options {
    type                       = "certificate-authentication"
    root_certificate_chain_arn = "arn:aws:acm:us-east-1:123456789012:certificate/demo"
  }

  connection_log_options {
    enabled = false
  }

  tags = local.common_tags
}

resource "aws_networkfirewall_firewall" "main" {
  name                = "platform-firewall"
  firewall_policy_arn = "arn:aws:network-firewall:us-east-1:123456789012:firewall-policy/demo"
  vpc_id              = aws_vpc.main.id

  subnet_mapping {
    subnet_id = aws_subnet.private_a.id
  }

  subnet_mapping {
    subnet_id = aws_subnet.private_b.id
  }

  tags = local.common_tags
}

resource "aws_verifiedaccess_instance" "main" {
  description = "platform-verified-access"
  tags        = local.common_tags
}

resource "aws_verifiedaccess_trust_provider" "idp" {
  policy_reference_name    = "idp"
  trust_provider_type      = "user"
  user_trust_provider_type = "oidc"

  oidc_options {
    issuer                 = "https://idp.example.com"
    authorization_endpoint = "https://idp.example.com/authorize"
    token_endpoint         = "https://idp.example.com/token"
    user_info_endpoint     = "https://idp.example.com/userinfo"
    client_id              = "demo-client-id"
    client_secret          = "demo-client-secret"
  }

  tags = local.common_tags
}

resource "aws_verifiedaccess_group" "app" {
  verifiedaccess_instance_id = aws_verifiedaccess_instance.main.id
  tags                       = local.common_tags
}

resource "aws_verifiedaccess_endpoint" "app" {
  application_domain     = "app.example.com"
  attachment_type         = "vpc"
  description             = "platform app endpoint"
  domain_certificate_arn  = "arn:aws:acm:us-east-1:123456789012:certificate/demo"
  endpoint_domain_prefix  = "app"
  endpoint_type           = "network-interface"
  verified_access_group_id = aws_verifiedaccess_group.app.id

  network_interface_options {
    network_interface_id = "eni-demo"
    port                 = 443
    protocol             = "https"
  }

  security_group_ids = [aws_security_group.web.id]
  tags                = local.common_tags
}

resource "aws_vpclattice_service_network" "main" {
  name      = "platform-lattice"
  auth_type = "AWS_IAM"
  tags      = local.common_tags
}

resource "aws_vpclattice_service" "api" {
  name      = "platform-lattice-api"
  auth_type = "AWS_IAM"
  tags      = local.common_tags
}

resource "aws_vpclattice_service_network_service_association" "api" {
  service_identifier         = aws_vpclattice_service.api.id
  service_network_identifier = aws_vpclattice_service_network.main.id
  tags                       = local.common_tags
}

resource "aws_dx_connection" "primary" {
  name      = "platform-dx"
  bandwidth = "1Gbps"
  location  = "EqDC2"
  tags      = local.common_tags
}

resource "aws_route53_resolver_endpoint" "outbound" {
  name      = "platform-resolver-outbound"
  direction = "OUTBOUND"

  security_group_ids = [aws_security_group.data.id]

  ip_address {
    subnet_id = aws_subnet.private_a.id
  }

  ip_address {
    subnet_id = aws_subnet.private_b.id
  }

  tags = local.common_tags
}

# ============================================================
# Edge / DNS / TLS / WAF
# ============================================================

resource "aws_s3_bucket" "assets" {
  bucket = "platform-assets-demo"
  tags   = merge(local.common_tags, { Name = "platform-assets" })
}

resource "aws_s3_bucket" "assets_replica" {
  bucket = "platform-assets-demo-replica"
  tags   = merge(local.common_tags, { Name = "platform-assets-replica" })
}

resource "aws_s3_bucket_versioning" "assets" {
  bucket = aws_s3_bucket.assets.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_replication_configuration" "assets" {
  bucket = aws_s3_bucket.assets.id
  role   = "arn:aws:iam::123456789012:role/replication"

  rule {
    id     = "replicate-all"
    status = "Enabled"

    destination {
      bucket = aws_s3_bucket.assets_replica.arn
    }
  }

  depends_on = [aws_s3_bucket_versioning.assets]
}

resource "aws_cloudfront_distribution" "cdn" {
  enabled = true

  origin {
    domain_name = aws_s3_bucket.assets.bucket_regional_domain_name
    origin_id   = "assets"

    origin_shield {
      enabled              = true
      origin_shield_region = "us-east-1"
    }
  }

  default_cache_behavior {
    target_origin_id       = "assets"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods          = ["GET", "HEAD"]
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = true
  }

  tags = local.common_tags
}

resource "aws_acm_certificate" "app" {
  domain_name               = "app.example.com"
  subject_alternative_names = ["*.app.example.com"]
  validation_method         = "DNS"

  tags = local.common_tags
}

resource "aws_acmpca_certificate_authority" "root" {
  type = "ROOT"

  certificate_authority_configuration {
    key_algorithm     = "RSA_2048"
    signing_algorithm = "SHA256WITHRSA"

    subject {
      common_name = "platform-root-ca"
    }
  }

  tags = local.common_tags
}

resource "aws_route53_zone" "app" {
  name = "app.example.com"
  tags = local.common_tags
}

resource "aws_route53_health_check" "app" {
  fqdn              = "app.example.com"
  port              = 443
  type              = "HTTPS"
  request_interval  = 10
  measure_latency   = true

  tags = local.common_tags
}

resource "aws_route53recoverycontrolconfig_cluster" "app" {
  name = "platform-arc-cluster"
}

resource "aws_wafv2_web_acl" "app" {
  name  = "platform-waf"
  scope = "CLOUDFRONT"

  default_action {
    allow {}
  }

  rule {
    name     = "rate-limit"
    priority = 1

    action {
      block {}
    }

    statement {
      rate_based_statement {
        limit              = 2000
        aggregate_key_type = "IP"
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "rate-limit"
      sampled_requests_enabled   = true
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = "platform-waf"
    sampled_requests_enabled   = true
  }

  tags = local.common_tags
}

resource "aws_fms_policy" "baseline" {
  name                  = "platform-fms-baseline"
  exclude_resource_tags = false

  security_service_policy_data {
    type = "WAFV2"
  }

  resource_type_list = ["AWS::ElasticLoadBalancingV2::LoadBalancer"]
}

resource "aws_shield_protection" "alb" {
  name         = "platform-shield-alb"
  resource_arn = aws_lb.app.arn
}

# ============================================================
# Load balancing
# ============================================================

resource "aws_lb" "app" {
  name               = "platform-alb"
  load_balancer_type = "application"
  subnets            = [aws_subnet.public_a.id, aws_subnet.public_b.id]
  security_groups    = [aws_security_group.web.id]
  tags               = local.common_tags
}

resource "aws_lb" "internal_nlb" {
  name               = "platform-nlb"
  load_balancer_type = "network"
  internal           = true
  subnets            = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  tags               = local.common_tags
}

# ============================================================
# Compute: EC2, ASG, Capacity Reservation, Dedicated Host,
# ECS/Fargate, EKS, Lambda, App Runner, Lightsail, WorkSpaces
# ============================================================

resource "aws_instance" "bastion" {
  ami               = "ami-0c101f26f147fa7fd"
  instance_type     = "t3.small"
  availability_zone = "us-east-1a"
  subnet_id         = aws_subnet.public_a.id

  root_block_device {
    volume_size = 20
    volume_type = "gp3"
  }

  tags = merge(local.common_tags, { Name = "bastion" })
}

resource "aws_ebs_volume" "shared_data" {
  availability_zone = "us-east-1a"
  size              = 200
  type              = "gp3"
  iops              = 4000
  throughput        = 250
  tags              = merge(local.common_tags, { Name = "shared-data" })
}

resource "aws_ebs_snapshot" "shared_data" {
  volume_id = aws_ebs_volume.shared_data.id
  tags      = local.common_tags
}

resource "aws_ec2_capacity_reservation" "web_reserved" {
  instance_type           = "m5.large"
  instance_platform       = "Linux/UNIX"
  availability_zone       = "us-east-1a"
  instance_count          = 2
  tags                    = local.common_tags
}

resource "aws_ec2_host" "dedicated" {
  instance_family   = "m5"
  availability_zone = "us-east-1a"
  tags              = local.common_tags
}

resource "aws_launch_template" "web" {
  name          = "platform-web-lt"
  image_id      = "ami-0c101f26f147fa7fd"
  instance_type = "m6i.large"

  block_device_mappings {
    device_name = "/dev/xvda"

    ebs {
      volume_size = 40
      volume_type = "gp3"
    }
  }

  tags = local.common_tags
}

resource "aws_autoscaling_group" "web" {
  name                = "platform-web-asg"
  desired_capacity    = 4
  min_size            = 2
  max_size            = 8
  vpc_zone_identifier = [aws_subnet.private_a.id, aws_subnet.private_b.id]

  launch_template {
    id      = aws_launch_template.web.id
    version = "$Latest"
  }

  tag {
    key                 = "Name"
    value               = "platform-web-asg"
    propagate_at_launch = true
  }
}

resource "aws_ecs_cluster" "main" {
  name = "platform-cluster"
  tags = local.common_tags
}

resource "aws_ecs_task_definition" "api" {
  family                   = "platform-api"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "1024"
  memory                   = "2048"

  ephemeral_storage {
    size_in_gib = 40
  }

  container_definitions = jsonencode([
    {
      name  = "api"
      image = "platform/api:latest"
    }
  ])

  tags = local.common_tags
}

resource "aws_ecs_service" "api" {
  name            = "platform-api"
  cluster         = aws_ecs_cluster.main.id
  task_definition = aws_ecs_task_definition.api.arn
  desired_count   = 3
  launch_type     = "FARGATE"

  network_configuration {
    subnets         = [aws_subnet.private_a.id, aws_subnet.private_b.id]
    security_groups = [aws_security_group.web.id]
  }

  tags = local.common_tags
}

resource "aws_eks_cluster" "main" {
  name     = "platform-eks"
  role_arn = "arn:aws:iam::123456789012:role/eks-cluster"

  vpc_config {
    subnet_ids = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  }

  tags = local.common_tags
}

resource "aws_eks_node_group" "workers" {
  cluster_name    = aws_eks_cluster.main.name
  node_group_name = "platform-workers"
  node_role_arn   = "arn:aws:iam::123456789012:role/eks-node"
  subnet_ids      = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  instance_types  = ["m6i.large"]

  scaling_config {
    desired_size = 3
    min_size     = 2
    max_size     = 6
  }

  tags = local.common_tags
}

resource "aws_eks_fargate_profile" "batch" {
  cluster_name           = aws_eks_cluster.main.name
  fargate_profile_name   = "platform-fargate-batch"
  pod_execution_role_arn = "arn:aws:iam::123456789012:role/eks-fargate"
  subnet_ids             = [aws_subnet.private_a.id, aws_subnet.private_b.id]

  selector {
    namespace = "batch"
  }

  tags = local.common_tags
}

resource "aws_iam_role" "lambda_exec" {
  name = "platform-lambda-exec"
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
  function_name = "platform-api"
  role          = aws_iam_role.lambda_exec.arn
  runtime       = "python3.12"
  handler       = "app.handler"
  memory_size   = 1024
  timeout       = 15
  filename      = "lambda.zip"
  tags          = local.common_tags
}

resource "aws_lambda_function" "worker_arm" {
  function_name = "platform-worker-arm"
  role          = aws_iam_role.lambda_exec.arn
  runtime       = "python3.12"
  handler       = "worker.handler"
  memory_size   = 2048
  timeout       = 60
  architectures = ["arm64"]
  filename      = "lambda.zip"
  tags          = local.common_tags
}

resource "aws_lambda_provisioned_concurrency_config" "api" {
  function_name                     = aws_lambda_function.api.function_name
  qualifier                         = "$LATEST"
  provisioned_concurrent_executions = 5
}

resource "aws_apprunner_service" "api" {
  service_name = "platform-apprunner"

  source_configuration {
    image_repository {
      image_identifier      = "public.ecr.aws/aws-containers/hello-app-runner:latest"
      image_repository_type = "ECR_PUBLIC"
    }
  }

  tags = local.common_tags
}

resource "aws_lightsail_instance" "tools" {
  name              = "platform-tools"
  availability_zone = "us-east-1a"
  blueprint_id      = "amazon_linux_2"
  bundle_id         = "medium_2_0"
  tags              = local.common_tags
}

resource "aws_lightsail_database" "small_db" {
  relational_database_name = "platform-lightsail-db"
  availability_zone         = "us-east-1a"
  master_database_name      = "app"
  master_username           = "app"
  master_password           = "REPLACE_ME"
  blueprint_id              = "postgres_15"
  bundle_id                 = "small_2_0"
  tags                      = local.common_tags
}

resource "aws_lightsail_container_service" "internal_tool" {
  name        = "platform-lightsail-container"
  power       = "small"
  scale       = 2
  is_disabled = false
  tags        = local.common_tags
}

resource "aws_workspaces_workspace" "engineer" {
  directory_id = "d-demo000000"
  bundle_id    = "wsb-demo00000"
  user_name    = "jdoe"

  workspace_properties {
    compute_type_name = "STANDARD"
    running_mode      = "AUTO_STOP"
  }

  tags = local.common_tags
}

resource "aws_directory_service_directory" "corp" {
  name     = "corp.example.com"
  password = "REPLACE_ME_1234"
  edition  = "Standard"
  type     = "MicrosoftAD"
  size     = "Small"

  vpc_settings {
    vpc_id     = aws_vpc.main.id
    subnet_ids = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  }

  tags = local.common_tags
}

resource "aws_codebuild_fleet" "ci" {
  name             = "platform-ci-fleet"
  base_capacity    = 2
  compute_type     = "BUILD_GENERAL1_MEDIUM"
  environment_type = "LINUX_CONTAINER"
}

resource "aws_codepipeline" "release" {
  name     = "platform-release"
  role_arn = "arn:aws:iam::123456789012:role/codepipeline"

  artifact_store {
    location = aws_s3_bucket.assets.bucket
    type     = "S3"
  }

  stage {
    name = "Source"

    action {
      name             = "Source"
      category         = "Source"
      owner            = "AWS"
      provider         = "S3"
      version          = "1"
      output_artifacts = ["source_output"]

      configuration = {
        S3Bucket    = aws_s3_bucket.assets.bucket
        S3ObjectKey = "source.zip"
      }
    }
  }

  stage {
    name = "Deploy"

    action {
      name            = "Deploy"
      category        = "Deploy"
      owner           = "AWS"
      provider        = "CloudFormation"
      version         = "1"
      input_artifacts = ["source_output"]

      configuration = {
        ActionMode    = "CREATE_UPDATE"
        StackName     = "platform-stack"
        TemplatePath  = "source_output::template.yaml"
      }
    }
  }
}

# ============================================================
# Data stores: RDS/Aurora, DynamoDB, ElastiCache, MemoryDB,
# Redshift, OpenSearch, DocumentDB, Neptune, MSK, Timestream
# ============================================================

resource "aws_db_subnet_group" "data" {
  name       = "platform-data-subnets"
  subnet_ids = [aws_subnet.data_a.id, aws_subnet.data_b.id]
  tags       = local.common_tags
}

resource "aws_db_instance" "primary" {
  identifier              = "platform-db"
  engine                  = "postgres"
  engine_version          = "15.7"
  instance_class          = "db.r6g.xlarge"
  allocated_storage       = 200
  storage_type            = "gp3"
  multi_az                = true
  backup_retention_period = 14
  db_subnet_group_name    = aws_db_subnet_group.data.name
  username                = "app"
  password                = "REPLACE_ME"
  skip_final_snapshot     = true
  tags                    = local.common_tags
}

resource "aws_rds_cluster" "aurora" {
  cluster_identifier     = "platform-aurora"
  engine                 = "aurora-postgresql"
  engine_mode            = "provisioned"
  database_name          = "app"
  master_username        = "app"
  master_password        = "REPLACE_ME"
  db_subnet_group_name   = aws_db_subnet_group.data.name
  skip_final_snapshot    = true

  serverlessv2_scaling_configuration {
    min_capacity = 2
    max_capacity = 16
  }

  tags = local.common_tags
}

resource "aws_rds_cluster_instance" "aurora_writer" {
  identifier         = "platform-aurora-writer"
  cluster_identifier = aws_rds_cluster.aurora.id
  instance_class     = "db.serverless"
  engine             = aws_rds_cluster.aurora.engine
  tags               = local.common_tags
}

resource "aws_rds_cluster_instance" "aurora_reader" {
  identifier         = "platform-aurora-reader"
  cluster_identifier = aws_rds_cluster.aurora.id
  instance_class     = "db.serverless"
  engine             = aws_rds_cluster.aurora.engine
  tags               = local.common_tags
}

resource "aws_db_proxy" "aurora_proxy" {
  name                   = "platform-rds-proxy"
  engine_family          = "POSTGRESQL"
  role_arn               = "arn:aws:iam::123456789012:role/rds-proxy"
  vpc_subnet_ids         = [aws_subnet.data_a.id, aws_subnet.data_b.id]

  auth {
    auth_scheme = "SECRETS"
    secret_arn  = "arn:aws:secretsmanager:us-east-1:123456789012:secret:demo"
  }

  tags = local.common_tags
}

resource "aws_dynamodb_table" "sessions" {
  name         = "platform-sessions"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "session_id"

  attribute {
    name = "session_id"
    type = "S"
  }

  replica {
    region_name = "us-west-2"
  }

  tags = local.common_tags
}

resource "aws_dynamodb_table" "orders" {
  name           = "platform-orders"
  billing_mode   = "PROVISIONED"
  read_capacity  = 20
  write_capacity = 20
  hash_key       = "order_id"
  table_class    = "STANDARD_INFREQUENT_ACCESS"

  attribute {
    name = "order_id"
    type = "S"
  }

  tags = local.common_tags
}

resource "aws_dax_cluster" "orders_cache" {
  cluster_name       = "platform-dax"
  iam_role_arn       = "arn:aws:iam::123456789012:role/dax"
  node_type          = "dax.r5.large"
  replication_factor = 3
  tags               = local.common_tags
}

resource "aws_elasticache_replication_group" "redis" {
  replication_group_id       = "platform-redis"
  description                = "platform redis"
  engine                     = "redis"
  node_type                  = "cache.r6g.large"
  num_node_groups            = 2
  replicas_per_node_group    = 1
  automatic_failover_enabled = true
  tags                       = local.common_tags
}

resource "aws_elasticache_serverless_cache" "sessions_cache" {
  engine       = "valkey"
  name         = "platform-serverless-cache"

  cache_usage_limits {
    data_storage {
      maximum = 10
      unit    = "GB"
    }
  }

  tags = local.common_tags
}

resource "aws_memorydb_cluster" "ratings" {
  name                   = "platform-memorydb"
  node_type               = "db.r6g.large"
  num_shards              = 2
  num_replicas_per_shard  = 1
  acl_name                = "open-access"
  tags                    = local.common_tags
}

resource "aws_redshift_cluster" "warehouse" {
  cluster_identifier = "platform-redshift"
  node_type           = "ra3.xlplus"
  number_of_nodes     = 3
  cluster_type        = "multi-node"
  master_username      = "app"
  master_password      = "ReplaceMe1234"
  database_name        = "analytics"
  skip_final_snapshot  = true
  tags                 = local.common_tags
}

resource "aws_redshiftserverless_namespace" "analytics" {
  namespace_name = "platform-analytics-ns"
  tags           = local.common_tags
}

resource "aws_redshiftserverless_workgroup" "analytics" {
  namespace_name = aws_redshiftserverless_namespace.analytics.namespace_name
  workgroup_name = "platform-analytics-wg"
  base_capacity  = 32
  tags           = local.common_tags
}

resource "aws_opensearch_domain" "search" {
  domain_name    = "platform-search"
  engine_version = "OpenSearch_2.11"

  cluster_config {
    instance_type          = "r6g.large.search"
    instance_count         = 3
    dedicated_master_enabled = true
    dedicated_master_type    = "r6g.large.search"
    dedicated_master_count   = 3

    warm_enabled = true
    warm_type    = "ultrawarm1.medium.search"
    warm_count   = 2
  }

  ebs_options {
    ebs_enabled = true
    volume_type = "gp3"
    volume_size = 200
  }

  tags = local.common_tags
}

resource "aws_opensearchserverless_collection" "logs" {
  name = "platform-logs-collection"
  type = "TIMESERIES"
  tags = local.common_tags
}

resource "aws_docdb_cluster" "documents" {
  cluster_identifier      = "platform-docdb"
  engine                  = "docdb"
  master_username         = "app"
  master_password         = "REPLACE_ME"
  backup_retention_period = 7
  skip_final_snapshot     = true
  tags                    = local.common_tags
}

resource "aws_docdb_cluster_instance" "documents" {
  count              = 2
  identifier         = "platform-docdb-${count.index}"
  cluster_identifier = aws_docdb_cluster.documents.id
  instance_class     = "db.r6g.large"
  tags               = local.common_tags
}

resource "aws_neptune_cluster" "graph" {
  cluster_identifier                  = "platform-neptune"
  engine                              = "neptune"
  skip_final_snapshot                 = true

  serverless_v2_scaling_configuration {
    min_capacity = 2
    max_capacity = 32
  }

  tags = local.common_tags
}

resource "aws_neptune_cluster_instance" "graph" {
  identifier         = "platform-neptune-0"
  cluster_identifier = aws_neptune_cluster.graph.id
  instance_class     = "db.serverless"
  engine             = "neptune"
  tags               = local.common_tags
}

resource "aws_msk_cluster" "events" {
  cluster_name           = "platform-msk"
  kafka_version          = "3.6.0"
  number_of_broker_nodes = 3

  broker_node_group_info {
    instance_type   = "kafka.m5.large"
    client_subnets  = [aws_subnet.data_a.id, aws_subnet.data_b.id]
    security_groups = [aws_security_group.data.id]

    storage_info {
      ebs_storage_info {
        volume_size = 500
      }
    }
  }

  tags = local.common_tags
}

resource "aws_timestreaminfluxdb_db_instance" "metrics" {
  name                   = "platform-influx"
  username                = "admin"
  password                = "ReplaceMe1234"
  db_instance_type        = "db.influx.large"
  vpc_subnet_ids          = [aws_subnet.data_a.id]
  vpc_security_group_ids  = [aws_security_group.data.id]
  allocated_storage       = 100
  bucket                  = "metrics"
  organization            = "platform"
  tags                    = local.common_tags
}

resource "aws_fsx_windows_file_system" "shares" {
  storage_capacity    = 300
  subnet_ids          = [aws_subnet.data_a.id]
  throughput_capacity = 32
  active_directory_id = aws_directory_service_directory.corp.id
  tags                = local.common_tags
}

resource "aws_efs_file_system" "shared" {
  creation_token = "platform-efs"
  tags           = local.common_tags
}

resource "aws_backup_vault" "primary" {
  name = "platform-backup-vault"
  tags = local.common_tags
}

# ============================================================
# Messaging / streaming
# ============================================================

resource "aws_sqs_queue" "jobs" {
  name = "platform-jobs"
  tags = local.common_tags
}

resource "aws_sns_topic" "alerts" {
  name = "platform-alerts"
  tags = local.common_tags
}

resource "aws_kinesis_stream" "events" {
  name             = "platform-events"
  shard_count      = 8
  retention_period = 72
  tags             = local.common_tags
}

resource "aws_kinesis_stream_consumer" "events_efo" {
  name       = "platform-events-efo"
  stream_arn = aws_kinesis_stream.events.arn
}

resource "aws_kinesis_firehose_delivery_stream" "events_to_s3" {
  name        = "platform-events-firehose"
  destination = "extended_s3"

  extended_s3_configuration {
    role_arn   = "arn:aws:iam::123456789012:role/firehose"
    bucket_arn = aws_s3_bucket.assets.arn
  }

  tags = local.common_tags
}

resource "aws_kinesisanalyticsv2_application" "stream_processor" {
  name                   = "platform-kda"
  runtime_environment    = "FLINK-1_18"
  service_execution_role = "arn:aws:iam::123456789012:role/kda"

  application_configuration {
    application_code_configuration {
      code_content_type = "ZIPFILE"

      code_content {
        s3_content_location {
          bucket_arn = aws_s3_bucket.assets.arn
          file_key   = "flink/app.zip"
        }
      }
    }

    flink_application_configuration {
      parallelism_configuration {
        configuration_type = "DEFAULT"
      }
    }
  }

  tags = local.common_tags
}

resource "aws_mq_broker" "orders_broker" {
  broker_name        = "platform-mq"
  engine_type        = "ActiveMQ"
  engine_version      = "5.17.6"
  host_instance_type  = "mq.m5.large"
  deployment_mode     = "ACTIVE_STANDBY_MULTI_AZ"

  user {
    username = "app"
    password = "REPLACE_ME1234"
  }

  tags = local.common_tags
}

resource "aws_glue_job" "etl" {
  name              = "platform-etl"
  role_arn          = "arn:aws:iam::123456789012:role/glue"
  worker_type       = "G.2X"
  number_of_workers = 10

  command {
    name            = "glueetl"
    script_location = "s3://platform-assets-demo/scripts/etl.py"
  }

  tags = local.common_tags
}

resource "aws_mwaa_environment" "orchestration" {
  name               = "platform-airflow"
  environment_class  = "mw1.medium"
  execution_role_arn = "arn:aws:iam::123456789012:role/mwaa"
  source_bucket_arn  = aws_s3_bucket.assets.arn
  dag_s3_path        = "dags/"

  network_configuration {
    security_group_ids = [aws_security_group.data.id]
    subnet_ids         = [aws_subnet.private_a.id, aws_subnet.private_b.id]
  }

  tags = local.common_tags
}

# ============================================================
# Analytics / ML
# ============================================================

resource "aws_sagemaker_notebook_instance" "research" {
  name          = "platform-notebook"
  role_arn      = "arn:aws:iam::123456789012:role/sagemaker"
  instance_type = "ml.m5.xlarge"
  tags          = local.common_tags
}

resource "aws_athena_capacity_reservation" "reporting" {
  name         = "platform-athena-reservation"
  target_dpus  = 48
}

resource "aws_dms_replication_instance" "cdc" {
  replication_instance_id    = "platform-dms"
  replication_instance_class = "dms.r5.large"
  allocated_storage          = 100
  multi_az                   = true
  tags                       = local.common_tags
}

resource "aws_emr_cluster" "batch" {
  name          = "platform-emr"
  release_label = "emr-7.1.0"
  applications  = ["Spark"]

  master_instance_group {
    instance_type = "m6g.xlarge"
  }

  core_instance_group {
    instance_type  = "m6g.xlarge"
    instance_count = 4
  }

  service_role = "EMR_DefaultRole"
  tags         = local.common_tags
}

# ============================================================
# API / misc managed services
# ============================================================

resource "aws_api_gateway_rest_api" "public" {
  name = "platform-api"
  tags = local.common_tags
}

resource "aws_api_gateway_stage" "prod" {
  stage_name    = "prod"
  rest_api_id   = aws_api_gateway_rest_api.public.id
  deployment_id = "demo-deployment-id"

  cache_cluster_enabled = true
  cache_cluster_size    = "6.1"
}

resource "aws_ecr_repository" "api_images" {
  name = "platform/api"
  tags = local.common_tags
}

resource "aws_secretsmanager_secret" "db_password" {
  name = "platform/db-password"
  tags = local.common_tags
}

resource "aws_kms_key" "primary" {
  description = "platform primary key"
  tags        = local.common_tags
}

resource "aws_cloudhsm_v2_cluster" "hsm" {
  hsm_type   = "hsm1.medium"
  subnet_ids = [aws_subnet.data_a.id, aws_subnet.data_b.id]
  tags       = local.common_tags
}

resource "aws_ssm_parameter" "feature_flags" {
  name  = "/platform/feature-flags"
  type  = "String"
  tier  = "Advanced"
  value = "{}"
  tags  = local.common_tags
}

resource "aws_transfer_server" "sftp" {
  protocols = ["SFTP", "FTPS"]
  tags      = local.common_tags
}

resource "aws_guardduty_detector" "main" {
  enable = true
  tags   = local.common_tags
}

resource "aws_securityhub_account" "main" {}

resource "aws_config_configuration_recorder" "main" {
  name     = "platform-config"
  role_arn = "arn:aws:iam::123456789012:role/config"
}

resource "aws_cloudtrail" "audit" {
  name           = "platform-trail"
  s3_bucket_name = aws_s3_bucket.assets.bucket
  tags           = local.common_tags
}

resource "aws_cloudwatch_log_group" "api" {
  name              = "/platform/api"
  retention_in_days = 30
  tags              = local.common_tags
}

resource "aws_cloudwatch_log_group" "worker" {
  name              = "/platform/worker"
  retention_in_days = 30
  tags              = local.common_tags
}

resource "aws_cloudwatch_metric_alarm" "api_errors" {
  alarm_name          = "platform-api-errors"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 2
  metric_name         = "Errors"
  namespace           = "AWS/Lambda"
  period              = 60
  statistic           = "Sum"
  threshold           = 5
  tags                = local.common_tags
}

# ============================================================
# Batch 2: additional coverage not exercised above -- Step
# Functions, Aurora Serverless v1, SageMaker real-time
# inference, MSK Serverless, Neptune Analytics, Bedrock
# Provisioned Throughput, MediaConvert, GameLift, Kendra,
# CloudSearch, FSx Lustre, Storage Gateway FSx File Gateway,
# DocumentDB Elastic Cluster, ECR Public, OpenSearch Ingestion,
# Shield Subscription, ACM PCA Short-Lived Certificate mode,
# Kinesis on-demand, and an unresolved mixed_instances_policy ASG.
# ============================================================

resource "aws_rds_cluster" "aurora_v1" {
  cluster_identifier  = "platform-aurora-v1"
  engine              = "aurora-mysql"
  engine_mode         = "serverless"
  database_name       = "legacy"
  master_username     = "app"
  master_password     = "ReplaceMe1234"
  skip_final_snapshot = true

  scaling_configuration {
    min_capacity = 2
    max_capacity = 16
  }

  tags = local.common_tags
}

resource "aws_sagemaker_model" "classifier" {
  name               = "platform-classifier"
  execution_role_arn = "arn:aws:iam::123456789012:role/sagemaker"

  primary_container {
    image = "123456789012.dkr.ecr.us-east-1.amazonaws.com/classifier:latest"
  }

  tags = local.common_tags
}

resource "aws_sagemaker_endpoint_configuration" "classifier" {
  name = "platform-classifier-config"

  production_variants {
    variant_name           = "primary"
    model_name             = aws_sagemaker_model.classifier.name
    instance_type          = "ml.m5.xlarge"
    initial_instance_count = 2
  }

  tags = local.common_tags
}

resource "aws_sagemaker_endpoint" "classifier" {
  name                 = "platform-classifier-endpoint"
  endpoint_config_name = aws_sagemaker_endpoint_configuration.classifier.name
  tags                 = local.common_tags
}

resource "aws_sagemaker_app" "studio_notebook" {
  app_name          = "platform-studio-app"
  app_type          = "JupyterServer"
  domain_id         = "d-demo00000"
  user_profile_name = "jdoe"
  tags              = local.common_tags
}

resource "aws_msk_serverless_cluster" "streaming_serverless" {
  cluster_name = "platform-msk-serverless"

  vpc_config {
    subnet_ids = [aws_subnet.data_a.id, aws_subnet.data_b.id]
  }

  client_authentication {
    sasl {
      iam {
        enabled = true
      }
    }
  }

  tags = local.common_tags
}

resource "aws_neptunegraph_graph" "recommendations" {
  graph_name         = "platform-recommendations"
  provisioned_memory = 128
  tags               = local.common_tags
}

resource "aws_bedrock_provisioned_model_throughput" "nova_lite" {
  provisioned_model_name = "platform-nova-lite-throughput"
  model_arn               = "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-lite-v1:0:300k"
  model_units             = 2
}

resource "aws_media_convert_queue" "transcode" {
  name = "platform-transcode-queue"

  reservation_plan_settings {
    commitment     = "ONE_YEAR"
    renewal_type   = "AUTO_RENEW"
    reserved_slots = 5
  }

  tags = local.common_tags
}

resource "aws_gamelift_fleet" "match_servers" {
  name              = "platform-match-servers"
  ec2_instance_type = "c5.large"
  build_id          = "build-demo0000000000000"

  runtime_configuration {
    server_process {
      launch_path             = "/local/game/server"
      concurrent_executions   = 1
    }
  }

  tags = local.common_tags
}

resource "aws_kendra_index" "docs_search" {
  name     = "platform-docs-search"
  role_arn = "arn:aws:iam::123456789012:role/kendra"
  edition  = "DEVELOPER_EDITION"
  tags     = local.common_tags
}

resource "aws_cloudsearch_domain" "catalog_search" {
  name = "platform-catalog-search"

  scaling_parameters {
    desired_instance_type = "search.medium"
  }
}

resource "aws_fsx_lustre_file_system" "hpc_scratch" {
  storage_capacity = 1200
  subnet_ids       = [aws_subnet.data_a.id]
  deployment_type  = "PERSISTENT_2"
  tags             = local.common_tags
}

resource "aws_storagegateway_gateway" "fsx_gateway" {
  gateway_name      = "platform-fsx-gateway"
  gateway_timezone  = "GMT"
  gateway_type      = "FILE_FSX_SMB"
  gateway_ip_address = "203.0.113.20"
  tags              = local.common_tags
}

resource "aws_docdbelastic_cluster" "elastic_docs" {
  name                = "platform-docdb-elastic"
  admin_user_name     = "app"
  admin_user_password = "ReplaceMe1234"
  auth_type           = "PLAIN_TEXT"
  shard_capacity      = 4
  shard_count         = 2
  vpc_security_group_ids = [aws_security_group.data.id]
  subnet_ids              = [aws_subnet.data_a.id, aws_subnet.data_b.id]
  tags                    = local.common_tags
}

resource "aws_ecrpublic_repository" "public_images" {
  repository_name = "platform-public-images"
  tags             = local.common_tags
}

resource "aws_osis_pipeline" "log_ingestion" {
  pipeline_name = "platform-log-ingestion"
  min_units     = 2
  max_units     = 8

  pipeline_configuration_body = <<-EOF
    version: "2"
    log-pipeline:
      source:
        http:
          path: "/logs"
      sink:
        - opensearch:
            hosts: ["https://${aws_opensearch_domain.search.endpoint}"]
            index: "logs"
  EOF

  tags = local.common_tags
}

resource "aws_shield_subscription" "org_wide" {
  auto_renew = "ENABLED"
}

resource "aws_acmpca_certificate_authority" "short_lived" {
  type       = "ROOT"
  usage_mode = "SHORT_LIVED_CERTIFICATE"

  certificate_authority_configuration {
    key_algorithm     = "RSA_2048"
    signing_algorithm = "SHA256WITHRSA"

    subject {
      common_name = "platform-short-lived-ca"
    }
  }

  tags = local.common_tags
}

resource "aws_kinesis_stream" "clickstream" {
  name = "platform-clickstream"

  stream_mode_details {
    stream_mode = "ON_DEMAND"
  }

  tags = local.common_tags
}

resource "aws_launch_template" "mixed_fleet" {
  name          = "platform-mixed-fleet-lt"
  image_id      = "ami-0c101f26f147fa7fd"
  instance_type = "m6i.large"

  tags = local.common_tags
}

resource "aws_autoscaling_group" "mixed_fleet" {
  name                = "platform-mixed-fleet-asg"
  desired_capacity    = 3
  min_size            = 1
  max_size            = 6
  vpc_zone_identifier = [aws_subnet.private_a.id, aws_subnet.private_b.id]

  mixed_instances_policy {
    launch_template {
      launch_template_specification {
        launch_template_id = aws_launch_template.mixed_fleet.id
        version             = "$Latest"
      }

      override {
        instance_type = "m6i.large"
      }

      override {
        instance_type = "m6a.large"
      }
    }
  }

  tag {
    key                 = "Name"
    value               = "platform-mixed-fleet-asg"
    propagate_at_launch = true
  }
}
