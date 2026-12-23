# Public SSM AMI parameters (the OS comes from the path, so even the
# Windows one is answered) plus an arm64 Amazon Linux aws_ami.
provider "aws" {
  region = "us-east-1"
}

data "aws_ssm_parameter" "al2023" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"
}

data "aws_ssm_parameter" "windows" {
  name = "/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base"
}

data "aws_ami" "al2023_arm" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-arm64"]
  }

  filter {
    name   = "architecture"
    values = ["arm64"]
  }
}

resource "aws_instance" "linux" {
  ami           = data.aws_ssm_parameter.al2023.value
  instance_type = "m5.large"
}

resource "aws_instance" "windows" {
  ami           = data.aws_ssm_parameter.windows.value
  instance_type = "m5.large"
}

resource "aws_instance" "arm" {
  ami           = data.aws_ami.al2023_arm.id
  instance_type = "t4g.small"
}
