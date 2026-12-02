# Root config, included by every unit under live/ (find_in_parent_folders
# looks for this file name). Named root.hcl, not terragrunt.hcl: since
# Terragrunt 0.73 a terragrunt.hcl at the root is treated as a unit of its
# own, and Terragrunt 1.x rejects it as one.
remote_state {
  backend = "local"
  # Terragrunt writes the (empty) backend block into each unit's module, so
  # the modules themselves don't need to declare one.
  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }
  config = {
    path = "terraform.tfstate"
  }
}
