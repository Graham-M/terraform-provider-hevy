# terraform-provider-hevy

**Your workouts, as code.** Write a routine in Terraform, run
`terraform apply`, and it's waiting in [Hevy](https://www.hevyapp.com) on your
phone when you walk into the gym.

```hcl
terraform {
  required_providers {
    hevy = { source = "graham-m/hevy" }
  }
}

provider "hevy" {} # reads HEVY_API_KEY

locals {
  routines = {
    "Upper Body" = [
      { exercise = "Bench Press (Barbell)", kg = 60, reps = 8 },
      { exercise = "Bent Over Row (Barbell)", kg = 50, reps = 10 },
      { exercise = "Overhead Press (Barbell)", kg = 35, reps = 8 },
      { exercise = "Lateral Raise (Dumbbell)", kg = 8, reps = 15 },
    ]
    "Lower Body" = [
      { exercise = "Squat (Barbell)", kg = 80, reps = 6 },
      { exercise = "Romanian Deadlift (Barbell)", kg = 70, reps = 10 },
      { exercise = "Leg Press (Machine)", kg = 120, reps = 12 },
      { exercise = "Standing Calf Raise (Machine)", kg = 40, reps = 15 },
    ]
  }
}

data "hevy_exercise_template" "lift" {
  for_each = toset(flatten([for lifts in values(local.routines) : lifts[*].exercise]))
  title    = each.value
}

resource "hevy_routine" "this" {
  for_each = local.routines
  title    = each.key

  dynamic "exercise" {
    for_each = each.value
    content {
      exercise_template_id = data.hevy_exercise_template.lift[exercise.value.exercise].id
      rest_seconds         = 90

      dynamic "set" {
        for_each = range(3) # 3 working sets
        content {
          type      = "normal"
          weight_kg = exercise.value.kg
          reps      = exercise.value.reps
        }
      }
    }
  }
}
```

That's a two-day split: each routine is a list of lifts with a weight and
reps, and three working sets each. Add a day by adding a key. Next week,
change the bench from `60` to `62.5`. `terraform plan` shows you exactly what moves,
and `terraform apply` puts it on your phone. Your training plan gets a git
history, code review and a rollback button.

## Try it

1. Get a Hevy API key (needs Hevy Pro): <https://developers.hevy.com/api-key>
2. Save the example above as `main.tf`, then:

```sh
export HEVY_API_KEY=...   # never put the key in a .tf file
terraform init
terraform apply
```

3. Open Hevy. "Upper Body" and "Lower Body" are in your routines.

Exercises are looked up by their Hevy name, so you never copy an ID. A typo
fails the plan and suggests the closest names. Every set is also checked
against the exercise's type before anything is sent, so a timed set on a
barbell lift is caught at `plan`, not in the gym.

> **Status:** early. Reading and planning are tested against the live Hevy API;
> creating and updating so far only against a fake. Not yet on the Terraform
> Registry, so for now build it from source: see [TRYING.md](TRYING.md).

## What else it can do

| Kind | Names |
|---|---|
| Resources | `hevy_routine`, `hevy_routine_folder`, `hevy_pinned_note`, `hevy_body_measurement`, `hevy_exercise_template` (custom exercises) |
| Data sources | `hevy_user`, `hevy_exercise_template`, `hevy_exercise_templates`, `hevy_routine_folder`, `hevy_exercise_history` |
| Functions | `lb_to_kg`, `round_to`, `e1rm` (Epley), `progress` |

Progressive overload from your own logged workouts:

```hcl
data "hevy_exercise_history" "bench" {
  exercise_template_id = data.hevy_exercise_template.lift["Bench Press (Barbell)"].id
}

locals {
  bench_next = provider::hevy::round_to(
    data.hevy_exercise_history.bench.last_top_set_weight_kg + 2.5, 2.5
  )
}
```

Prefer one folder per training day? See the Terragrunt version in
[`examples/terragrunt-week`](examples/terragrunt-week). Full reference:
[docs/](docs/).

## Authentication

Exactly one of these must be configured.

**API key** (simplest; needs Hevy Pro). Set `HEVY_API_KEY` (or `api_key`). It is
sent as the `api-key` header.

**OAuth** (any Hevy account; what you want for CI or sharing). Hevy's OAuth
needs a client secret, which must not ship in a binary, so a small
[Cloudflare Worker](auth-worker/README.md) that you deploy holds it.

```sh
# one-time: sign in. Opens your browser; tokens go to ~/.config/hevy/token.json (mode 0600).
export HEVY_CLIENT_ID=...                  # public ID of your Hevy OAuth app
export HEVY_AUTH_URL=https://hevy-auth.example.workers.dev
go run ./cmd/hevy-login

# then, with no api_key set:
terraform plan                             # uses ~/.config/hevy/token.json
```

```hcl
provider "hevy" {
  token_file = "~/.config/hevy/token.json" # default; or HEVY_TOKEN_FILE
  auth_url   = "https://hevy-auth.example.workers.dev" # or HEVY_AUTH_URL
}
```

Hevy access tokens last an hour and refresh tokens are single use. The provider
refreshes the token (through the worker's `/refresh`) when under five minutes
remain, and rewrites the token file atomically. It does so under an exclusive
file lock (`<token_file>.lock`), so `terragrunt run --all` can start many
provider processes at once and only one refreshes; the rest pick up the result.
A 401 mid-run triggers one refresh and one retry. If a refresh is ever rejected,
run `hevy-login` again. Treat `token.json` like a password; the provider
refuses to read it if group or others can read it.

## Things the Hevy API cannot do

The public API has no DELETE for routines, routine folders, custom exercise
templates or body measurements, and no way to update a folder. The provider's
`destroy_mode` setting decides what `terraform destroy` does about that, and it
always warns:

- `rename` (default): a destroyed routine is renamed `[destroyed] <title>`.
  Hevy doesn't let you delete leg day. You may skip it at your own risk.
- `abandon`: the object is only removed from Terraform state.

Other resources with no delete are always abandoned. To get rid of something
completely, delete it in the Hevy app: the renamed `[destroyed]` routines are
easy to find there.

Deleting in the app works the other way round too. If you delete a routine
Terraform still manages, the next `terraform plan` notices it is gone and
`terraform apply` creates it again (with a new ID), so your config stays the
source of truth.

## Secrets

Your Hevy API key only ever goes in the `HEVY_API_KEY` environment variable (or
the sensitive `api_key` provider attribute). This repository runs
[gitleaks](https://github.com/gitleaks/gitleaks) in CI. Because a Hevy key is a
bare UUID, which generic scanners cannot recognise, CI also fails if any value
in a private denylist appears in the tree or in git history
(`scripts/denylist-check.sh`).

## Development

Everything runs with the Go toolchain (see `go.mod`):

```sh
go build ./...
go vet ./...
go test ./...          # uses an in-memory fake API; never contacts Hevy
go generate ./...      # regenerate the API client (internal/hevy) and docs
```

The API client in `internal/hevy/api` is generated by
[oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) from
[`api/openapi.json`](api/openapi.json), the OpenAPI document Hevy publishes at
<https://developers.hevy.com/openapi.json>.

## Releasing

Push a `vX.Y.Z` tag. The release workflow runs GoReleaser, which builds the
provider zips (plus a `hevy-login` zip per platform), `SHA256SUMS` signed with
the GPG key in the `GPG_PRIVATE_KEY` and `PASSPHRASE` repository secrets, and
the registry manifest. The matching public key must be added to your Terraform
Registry account.

## License

[MPL-2.0](LICENSE)
