# Included by every day. Gives each day its own state file and the same
# provider block. The provider reads your API key from HEVY_API_KEY.

remote_state {
  backend = "local"
  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }
  config = {
    path = "${get_parent_terragrunt_dir()}/.state/${path_relative_to_include()}/terraform.tfstate"
  }
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<-EOT
    terraform {
      required_providers {
        hevy = { source = "graham-m/hevy" }
      }
    }

    provider "hevy" {}
  EOT
}
