include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/default-sg"
}

inputs = {
  vpc_id = "vpc-demo"
}
