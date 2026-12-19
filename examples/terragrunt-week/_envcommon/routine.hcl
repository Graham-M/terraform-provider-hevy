# Shared by every weekday unit in every environment (live/prod, live/deload).
#
# A unit's terragrunt.hcl only has to include root.hcl and this file. The day
# is the unit's directory name (monday, tuesday, ...) and its exercises come
# from workouts/<day>.hcl. The environment (live/<env>/env.hcl) decides the
# intensity multiplier and the title prefix.

locals {
  repo_root = dirname(find_in_parent_folders("root.hcl"))
  env       = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  day       = basename(get_terragrunt_dir())
  workout   = read_terragrunt_config("${local.repo_root}/workouts/${local.day}.hcl").locals

  # Set HEVY_TITLE_PREFIX (e.g. "tryout - ") to practise without touching real
  # routine names. Hevy has no delete, so a throwaway prefix keeps it tidy.
  title_prefix = get_env("HEVY_TITLE_PREFIX", "")
}

terraform {
  source = "${local.repo_root}/modules/routine"
}

dependency "folder" {
  config_path = "../folder"

  mock_outputs = {
    id = "1" # a folder ID is a whole number; only used before the folder exists
  }
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

inputs = {
  title     = "${local.title_prefix}${local.env.title_prefix}${local.workout.title}"
  notes     = local.workout.notes
  folder_id = dependency.folder.outputs.id
  intensity = local.env.intensity
  rest_day  = local.workout.rest_day
  exercises = local.workout.exercises
}
