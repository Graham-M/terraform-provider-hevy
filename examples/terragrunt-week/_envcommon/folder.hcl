# Shared by the folder unit in every environment.

locals {
  repo_root    = dirname(find_in_parent_folders("root.hcl"))
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  title_prefix = get_env("HEVY_TITLE_PREFIX", "")
}

terraform {
  source = "${local.repo_root}/modules/folder"
}

inputs = {
  title = "${local.title_prefix}${local.env.folder_title}"
}
