provider "aws" {
  region = var.region
}

resource "aws_lb" "main" {
  name               = "app-lb"
  load_balancer_type = "application"
  region             = var.region
}

resource "aws_nat_gateway" "main" {
  subnet_id = "subnet-demo"
  region    = var.region
}

resource "aws_cloudfront_distribution" "cdn" {
  enabled = true
  region  = var.region
}
