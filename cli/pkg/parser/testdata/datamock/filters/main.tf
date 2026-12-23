# Filters and client-side options the provider applies after the call.
# Expected counts come from DescribeAvailabilityZones on 2026-12-22:
# us-east-1 has 21 zones in all (6 AZs + 15 Local Zones), 6 by default.
provider "aws" {
  region = "us-east-1"
}

data "aws_availability_zones" "every_zone" {
  all_availability_zones = true
}

data "aws_availability_zones" "azs_but_e" {
  exclude_names = ["us-east-1e"]
  filter {
    name   = "zone-type"
    values = ["availability-zone"]
  }
}

data "aws_ami" "al2023_regex" {
  most_recent = true
  owners      = ["amazon"]
  name_regex  = "^al2023-ami-2023\\.\\d+\\.\\d+\\.\\d+-kernel-6\\.\\d+-x86_64$"
  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
}

resource "aws_nat_gateway" "every_zone" {
  count             = length(data.aws_availability_zones.every_zone.names)
  subnet_id         = "subnet-0123456789abcdef0"
  connectivity_type = "private"
}

resource "aws_eip" "azs_but_e" {
  count  = length(data.aws_availability_zones.azs_but_e.names)
  domain = "vpc"
}

resource "aws_instance" "app" {
  ami           = data.aws_ami.al2023_regex.id
  instance_type = "t3.micro"
}
