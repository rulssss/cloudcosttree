variable "memory_size" {
  type    = number
  default = 128
}

variable "billing_mode" {
  type    = string
  default = "PROVISIONED"
}

variable "read_capacity" {
  type    = number
  default = 5
}

variable "write_capacity" {
  type    = number
  default = 5
}

variable "region" {
  type    = string
  default = "us-east-1"
}
