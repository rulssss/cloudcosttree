provider "aws" {
  region = var.region
}

resource "aws_s3_bucket" "assets" {
  bucket = "atmos-demo-advanced-assets-${var.name_suffix}"
  region = var.region
}

resource "aws_ebs_volume" "data" {
  availability_zone = var.availability_zone
  size              = var.size_gb
  type              = var.volume_type
}
