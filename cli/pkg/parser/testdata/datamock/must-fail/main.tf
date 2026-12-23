# Every lookup here must keep asking for credentials.
provider "aws" {
  region = "us-east-1"
}

# Ubuntu Pro: a license-included image under Canonical's own account.
data "aws_ami" "ubuntu_pro" {
  most_recent = true
  owners      = ["099720109477"]
  filter {
    name   = "name"
    values = ["ubuntu-pro-server/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-pro-server-*"]
  }
}

# A pattern broader than an accepted family prefix.
data "aws_ami" "broad" {
  most_recent = true
  owners      = ["amazon"]
  filter {
    name   = "name"
    values = ["amzn2-*"]
  }
}

# An accepted name, but from your own account: could be anything.
data "aws_ami" "self" {
  most_recent = true
  owners      = ["self"]
  filter {
    name   = "name"
    values = ["al2023-ami-*"]
  }
}

# RHEL.
data "aws_ami" "rhel" {
  most_recent = true
  owners      = ["309956199498"]
  filter {
    name   = "name"
    values = ["RHEL-9.*_HVM-*-x86_64-*"]
  }
}

# A generic parameter: its value could be anything.
data "aws_ssm_parameter" "app" {
  name = "/myapp/instance_type"
}

# A public parameter whose value is a JSON document, not an AMI ID.
data "aws_ssm_parameter" "eks_json" {
  name = "/aws/service/eks/optimized-ami/1.31/amazon-linux-2023/x86_64/standard/recommended"
}

resource "aws_instance" "a" {
  ami           = data.aws_ami.ubuntu_pro.id
  instance_type = data.aws_ssm_parameter.app.value
}

resource "aws_instance" "b" {
  ami           = data.aws_ami.broad.id
  instance_type = "t3.micro"
}

resource "aws_instance" "c" {
  ami           = data.aws_ami.self.id
  instance_type = "t3.micro"
}

resource "aws_instance" "d" {
  ami           = data.aws_ami.rhel.id
  instance_type = "t3.micro"
  user_data     = data.aws_ssm_parameter.eks_json.value
}
