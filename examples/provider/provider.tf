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
