# Search cluster, production: self-managed search nodes in an Auto Scaling
# group behind an internal NLB, with a gp3 volume for index snapshots.
# Example for `cloudcosttree org report` -- never applied.

provider "aws" {
  region = "us-east-1"
  default_tags {
    tags = {
      team        = "search"
      environment = "prod"
      service     = "search-cluster"
    }
  }
}

resource "aws_launch_template" "node" {
  name_prefix   = "search-node-"
  image_id      = "ami-0abcdef1234567890"
  instance_type = "m6i.2xlarge"

  block_device_mappings {
    device_name = "/dev/xvda"
    ebs {
      volume_size = 200
      volume_type = "gp3"
    }
  }
}

resource "aws_autoscaling_group" "nodes" {
  name                = "search-nodes"
  min_size            = 3
  max_size            = 6
  desired_capacity    = 3
  vpc_zone_identifier = ["subnet-0a1b2c3d4e5f60011", "subnet-0a1b2c3d4e5f60012"]

  launch_template {
    id      = aws_launch_template.node.id
    version = "$Latest"
  }
}

resource "aws_lb" "search" {
  name               = "search-internal"
  internal           = true
  load_balancer_type = "network"
  subnets            = ["subnet-0a1b2c3d4e5f60011", "subnet-0a1b2c3d4e5f60012"]
}

resource "aws_ebs_volume" "index_snapshots" {
  availability_zone = "us-east-1a"
  size              = 1000
  type              = "gp3"
}
