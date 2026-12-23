provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

module "api" {
  source   = "./api"
  for_each = { small = 256, big = 2048 }
  name     = each.key
  memory   = each.value
}
