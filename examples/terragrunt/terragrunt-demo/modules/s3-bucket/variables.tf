variable "name" {
  description = "The name of the S3 bucket."
  type        = string
}

variable "force_destroy" {
  description = "Delete all objects when the bucket is destroyed."
  type        = bool
  default     = false
}
