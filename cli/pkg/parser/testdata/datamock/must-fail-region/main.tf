# A region without an embedded zone list keeps asking for credentials.
provider "aws" {
  region = "me-south-1"
}

data "aws_availability_zones" "available" {}

resource "aws_nat_gateway" "per_az" {
  count             = length(data.aws_availability_zones.available.names)
  subnet_id         = "subnet-0123456789abcdef0"
  connectivity_type = "private"
}
