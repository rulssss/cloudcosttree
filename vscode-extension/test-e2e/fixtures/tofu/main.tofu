# OpenTofu-only configuration (a .tofu file: Terraform ignores it). The
# provider has throwaway keys and skips every credential check, so planning
# it never calls AWS.
provider "aws" {
  region                      = "us-east-1"
  access_key                  = "e2e-fake"
  secret_key                  = "e2e-fake"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

resource "aws_db_instance" "orders" {
  identifier          = "orders"
  engine              = "postgres"
  instance_class      = "db.r6g.large"
  allocated_storage   = 100
  username            = "app"
  password            = "change-me-please-123"
  skip_final_snapshot = true
}

resource "aws_ebs_volume" "data" {
  availability_zone = "us-east-1a"
  size              = 200
  type              = "gp3"
}
