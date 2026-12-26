provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

variable "stage" {
  default = "prod"
}

# A literal argument.
module "lit" {
  source = "./svc"
  env    = "prod"
}

# A root variable.
module "fromvar" {
  source = "./svc"
  env    = var.stage
}

# A template over a root variable.
module "templ" {
  source = "./svc"
  env    = "${var.stage}"
}

# Not passed: the variable's default (staging), the other branch.
module "dflt" {
  source = "./svc"
}

# Through a function: not read, so nothing maps.
module "func" {
  source = "./svc"
  env    = lower("PROD")
}

# Passed down one more module.
module "wrap" {
  source = "./wrap"
  env    = "prod"
}
