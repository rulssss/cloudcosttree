# Fixture for generateIAMPolicy.test.ts. Deliberately real Terraform (not
# this tool's own YAML schema like the other test-e2e fixtures use) --
# pkg/iam's Terraform scanner (ScanTerraformHCL) is a purely static
# terraform-config-inspect read with no `terraform init`/`plan`, no
# provider, no network, no credentials, unlike the cost-analysis path the
# other e2e specs exercise (which needs a real live plan and so sticks to
# the native schema to stay fast/credential-free in CI).
resource "aws_s3_bucket" "assets" {
  bucket = "iam-e2e-demo-assets"
}

resource "aws_iam_role" "lambda_exec" {
  name = "iam-e2e-demo-lambda-exec"
}
