provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

resource "aws_amplify_app" "site" {
  name = "site"
}

resource "aws_eip" "e" {
  domain = "vpc"
}

resource "aws_security_group" "sg" {
  name = "sg"
}
