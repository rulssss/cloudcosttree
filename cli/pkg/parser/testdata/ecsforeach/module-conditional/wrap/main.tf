variable "env" {}

module "svc" {
  source = "../svc"
  env    = var.env
}
