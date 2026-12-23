data "aws_subnets" "all" {}

output "subnet_ids" {
  value = data.aws_subnets.all.ids
}
