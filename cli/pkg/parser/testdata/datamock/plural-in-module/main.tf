# A data "aws_subnets" inside a module makes every DescribeSubnets request
# ambiguous (same request as data "aws_subnet"), so the root's singular
# lookup must keep failing too.
provider "aws" {
  region = "us-west-2"
}

data "aws_subnet" "one" {
  id = "subnet-0123456789abcdef0"
}

module "lookup" {
  source = "./modules/lookup"
}

resource "aws_instance" "app" {
  ami           = "ami-0123456789abcdef0"
  instance_type = "t3.micro"
  subnet_id     = data.aws_subnet.one.id
  count         = length(module.lookup.subnet_ids)
}
