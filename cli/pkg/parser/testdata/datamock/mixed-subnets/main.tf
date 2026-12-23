# A Linux AMI (answered) next to aws_subnets used to count instances (not
# answered: it can change the total). Without credentials the error must
# name only aws_subnets.
provider "aws" {
  region = "us-west-2"
}

data "aws_vpc" "default" {
  default = true
}

data "aws_subnets" "default" {
  filter {
    name   = "vpc-id"
    values = [data.aws_vpc.default.id]
  }
}

data "aws_ami" "al2023" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-*-x86_64"]
  }
}

resource "aws_instance" "per_subnet" {
  count         = length(data.aws_subnets.default.ids)
  ami           = data.aws_ami.al2023.id
  instance_type = "t3.small"
  subnet_id     = data.aws_subnets.default.ids[count.index]
}
