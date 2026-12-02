include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/s3-bucket"
}

dependency "dev_storage" {
  config_path = "../../dev/storage"
}

inputs = {
  name = "prod-example-bucket"
}
