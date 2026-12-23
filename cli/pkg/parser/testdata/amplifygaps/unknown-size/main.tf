provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

variable "size" {
  type    = string
  default = null
}

resource "terraform_data" "size" {
  input = "LARGE_16GB"
}

resource "aws_amplify_app" "computed" {
  name = "computed"
  job_config {
    build_compute_type = terraform_data.size.output
  }
}

resource "aws_amplify_app" "nulled" {
  name = "nulled"
  job_config {
    build_compute_type = var.size
  }
}

resource "aws_amplify_app" "large" {
  name = "large"
  job_config {
    build_compute_type = "LARGE_16GB"
  }
}
