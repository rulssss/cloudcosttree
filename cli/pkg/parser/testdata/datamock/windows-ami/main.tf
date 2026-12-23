# A Windows AMI lookup: the mock must NOT answer it (the OS comes from the
# AMI's usage_operation), so without credentials this keeps asking for them.
provider "aws" {
  region = "us-east-1"
}

data "aws_ami" "windows" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["Windows_Server-2022-English-Full-Base-*"]
  }
}

resource "aws_instance" "app" {
  ami           = data.aws_ami.windows.id
  instance_type = "t3.medium"
}
