# Try it tonight

A hands-on path from "I have a checkout" to "my week of routines is in Hevy",
before the provider is on the Terraform Registry. About twenty minutes.

> **Read this first: Hevy has no delete.** The public API cannot delete
> routines, routine folders, custom exercises or body measurements. Whatever
> you create stays in your Hevy account. `terraform destroy` **renames** a
> routine to `[destroyed] <title>` (and warns), and **abandons** a folder (it
> leaves it and forgets it). So practise with a throwaway title or prefix, and
> only create the real thing once you are happy. A prefix such as
> `tryout - ` makes the leftovers easy to spot and tidy by hand in the app.

You need Hevy Pro for an API key (<https://developers.hevy.com/api-key>),
Terraform 1.10 or newer, and Go (to build the provider) or a release zip.

## 1. Get the provider binary

Build it from the repo:

```sh
go build -o ~/.local/share/hevy-dev/terraform-provider-hevy .
```

or take the one from a snapshot or release zip (`dist/` after
`goreleaser release --snapshot --clean --skip=sign,publish`):

```sh
mkdir -p ~/.local/share/hevy-dev
unzip -j dist/terraform-provider-hevy_*_linux_amd64.zip -d ~/.local/share/hevy-dev
mv ~/.local/share/hevy-dev/terraform-provider-hevy_v* ~/.local/share/hevy-dev/terraform-provider-hevy
```

## 2. Point Terraform at it (`dev_overrides`)

Put this in `~/.terraformrc` (or somewhere else and set `TF_CLI_CONFIG_FILE`):

```hcl
provider_installation {
  dev_overrides {
    "graham-m/hevy" = "/home/YOU/.local/share/hevy-dev" # the directory, absolute path
  }
  direct {}
}
```

With `dev_overrides` you skip `terraform init` for plain Terraform: run `plan`
and `apply` directly. Terraform prints a warning that overrides are in effect;
that is expected.

## 3. Give it your key, in your own shell only

```sh
export HEVY_API_KEY=...                   # paste it into your shell, not a file
# or read it from Vault:
export HEVY_API_KEY=$(vault kv get -field=key secrets/hevy/api-key)
```

Never put the key in a `.tf`, `.tfvars`, `.env` file or in shell history you
sync somewhere. The provider reads `HEVY_API_KEY` itself, and the key is not
stored in Terraform state.

## 4. Five lines that only read

In an empty directory, `main.tf`:

```hcl
terraform { required_providers { hevy = { source = "graham-m/hevy" } } }
provider "hevy" {}
data "hevy_user" "me" {}
data "hevy_exercise_template" "bench" { title = "Bench Press (Barbell)" }
output "me" { value = [data.hevy_user.me.username, data.hevy_exercise_template.bench.id] }
```

```sh
terraform plan
```

You should see your username and the template ID in the planned outputs.
Nothing was created. (A wrong title fails with the three closest titles.)

## 5. One throwaway routine

Add to `main.tf`:

```hcl
resource "hevy_routine" "practice" {
  title = "tryout - bench day"

  exercise {
    exercise_template_id = data.hevy_exercise_template.bench.id
    rest_seconds         = 120
    set {
      type      = "normal"
      weight_kg = 40
      reps      = 8
    }
  }
}
```

```sh
terraform apply        # creates it; open Hevy and look under your routines
terraform plan         # "No changes": plans are stable
terraform destroy      # renames it to "[destroyed] tryout - bench day", with a warning
```

That last line is the thing to see once with your own eyes: it is a rename, not
a delete. Tidy the leftover in the Hevy app.

## 6. The Terragrunt week

[`examples/terragrunt-week/`](examples/terragrunt-week/README.md) is a Push /
Pull / Legs / Upper / Lower / Conditioning / Rest week, plus a deload copy at
60% weights.

Terragrunt always runs `terraform init`, and `init` does not work with
`dev_overrides` for a provider that is not on the registry yet. For this step
install the binary as a local mirror instead (same binary, different
`~/.terraformrc`):

```sh
V=0.0.1
D=~/.terraform.d/mirror/registry.terraform.io/graham-m/hevy/$V/linux_amd64   # linux_arm64 / darwin_arm64 ...
mkdir -p "$D" && cp ~/.local/share/hevy-dev/terraform-provider-hevy "$D/terraform-provider-hevy_v$V"
```

```hcl
# ~/.terraformrc
provider_installation {
  filesystem_mirror {
    path    = "/home/YOU/.terraform.d/mirror"
    include = ["graham-m/hevy"]
  }
  direct {
    exclude = ["graham-m/hevy"]
  }
}
```

Then, with a throwaway prefix and local state (no S3 bucket needed yet):

```sh
cd examples/terragrunt-week/live/prod
export HEVY_TITLE_PREFIX="tryout - " HEVY_LOCAL_STATE=1
terragrunt run --all plan        # folder + six routines; Sunday is a rest day, nothing planned
terragrunt run --all apply
terragrunt run --all plan        # no changes
```

Try the deload week the same way from `live/deload`. When you are happy, drop
`HEVY_TITLE_PREFIX`, set the bucket and region in `root.hcl` and unset
`HEVY_LOCAL_STATE`. Remember `terragrunt run --all destroy` renames every
routine and abandons both folders.

Hevy limits how fast you can write: 40 routine creates and 20 routine updates
per five minutes per account, and 20 folder creates. A whole week is well inside
that, but running the prod and deload weeks back to back is close to the
update limit. The provider backs off and retries on `429`, so it slows down
rather than failing.

## OAuth instead of an API key

An API key needs Hevy Pro. OAuth works with any account, but Hevy's OAuth needs
a client secret that cannot live in a binary, so you must deploy the small
Cloudflare Worker that holds it first. See
[`auth-worker/README.md`](auth-worker/README.md). Once it is deployed, run
`hevy-login` once (from a release zip, or `go run ./cmd/hevy-login`) and drop
`HEVY_API_KEY`; the provider reads `~/.config/hevy/token.json`.
