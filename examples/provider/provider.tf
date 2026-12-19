terraform {
  required_providers {
    hevy = {
      source = "graham-m/hevy"
    }
  }
}

# The API key is read from the HEVY_API_KEY environment variable.
# Do not put it in a .tf file.
provider "hevy" {}

# Or sign in with OAuth (run hevy-login once; see the README):
#
# provider "hevy" {
#   token_file = "~/.config/hevy/token.json"
#   auth_url   = "https://hevy-auth.example.workers.dev"
# }
