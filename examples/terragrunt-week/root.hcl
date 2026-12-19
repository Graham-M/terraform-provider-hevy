# Root configuration, included by every unit under live/.
#
# State lives in S3 with Terraform's native lockfile (use_lockfile needs
# Terraform >= 1.10). Replace the two REPLACE_ME values before a real run, or
# set HEVY_LOCAL_STATE=1 to keep state in .local-state/ while you practise.

terraform_version_constraint = ">= 1.10.0"

locals {
  local_state = get_env("HEVY_LOCAL_STATE", "") != ""
}

remote_state {
  backend = local.local_state ? "local" : "s3"

  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }

  config = local.local_state ? {
    path = "${get_parent_terragrunt_dir()}/.local-state/${path_relative_to_include()}/terraform.tfstate"
    } : {
    bucket       = "REPLACE_ME-hevy-terraform-state" # your S3 bucket
    key          = "${path_relative_to_include()}/terraform.tfstate"
    region       = "REPLACE_ME-aws-region" # e.g. eu-west-2
    encrypt      = true
    use_lockfile = true # S3-native locking, no DynamoDB table
  }
}

# Every unit gets the same provider block. The API key is never written here:
# the provider reads it from HEVY_API_KEY in your shell.
generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<-EOT
    terraform {
      required_providers {
        hevy = {
          source = "graham-m/hevy"
        }
      }
    }

    provider "hevy" {}
  EOT
}
