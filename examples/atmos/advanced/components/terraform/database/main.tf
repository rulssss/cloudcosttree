provider "aws" {
  region = var.region
}

resource "aws_db_instance" "main" {
  engine                  = "mysql"
  instance_class           = var.instance_class
  allocated_storage        = var.allocated_storage
  storage_type             = var.storage_type
  multi_az                 = var.multi_az
  backup_retention_period  = var.backup_retention_period
  region                   = var.region
}
