# A minimal in-tree S3 bucket module so examples/terragrunt/terragrunt-demo/ resolves
# in a clean checkout. (An earlier version of this demo pointed its storage
# units at a git-ignored vendored copy of Gruntwork's
# terragrunt-infrastructure-modules-example, so `cloudcosttree
# examples/terragrunt/terragrunt-demo` only ever saw the default-sg unit for anyone
# who didn't have that checkout.)

resource "aws_s3_bucket" "bucket" {
  bucket        = var.name
  force_destroy = var.force_destroy
}

resource "aws_s3_bucket_public_access_block" "public_access" {
  bucket                  = aws_s3_bucket.bucket.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}
