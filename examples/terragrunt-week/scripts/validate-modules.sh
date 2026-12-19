#!/usr/bin/env bash
# Runs `terraform validate` on modules/routine and modules/folder against a
# real build of the provider, wired in with dev_overrides, so the HCL is
# checked against the provider's actual schema and function signatures
# (provider::hevy::round_to). Nothing here talks to Hevy and no API key is
# needed.
#
#   scripts/validate-modules.sh                 # go build the provider first
#   scripts/validate-modules.sh /path/to/bindir # dir holding terraform-provider-hevy
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

bindir="${1:-}"
if [ -z "$bindir" ]; then
  bindir="$work/bin"
  mkdir -p "$bindir"
  (cd "$here/../.." && go build -o "$bindir/terraform-provider-hevy" .)
fi
[ -x "$bindir/terraform-provider-hevy" ] || { echo "no terraform-provider-hevy in $bindir" >&2; exit 2; }

cat >"$work/terraformrc" <<RC
provider_installation {
  dev_overrides {
    "graham-m/hevy" = "$bindir"
  }
  direct {}
}
RC

for m in routine folder; do
  mkdir -p "$work/$m"
  cp "$here/modules/$m/"*.tf "$work/$m/"
  # What root.hcl generates into every unit.
  cat >"$work/$m/provider.tf" <<'TF'
terraform {
  required_providers {
    hevy = {
      source = "graham-m/hevy"
    }
  }
}

provider "hevy" {}
TF
  echo "== terraform validate modules/$m"
  (cd "$work/$m" && TF_CLI_CONFIG_FILE="$work/terraformrc" TF_IN_AUTOMATION=1 terraform validate -no-color)
done
