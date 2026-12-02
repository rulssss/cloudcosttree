variable "name_suffix" {
  type    = string
  default = "dev"
}

variable "region" {
  type    = string
  default = "us-east-1"
}

variable "availability_zone" {
  type    = string
  default = "us-east-1a"
}

variable "size_gb" {
  type    = number
  default = 20
}

variable "volume_type" {
  type    = string
  default = "gp3"
}
