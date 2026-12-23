variable "task_definition" { type = string }
module "inner" {
  source          = "./inner"
  task_definition = var.task_definition
}
