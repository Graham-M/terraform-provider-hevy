# terragrunt-week

Your training week as code: one Terragrunt unit per weekday, each a Hevy routine.
A deload week reuses the same workouts at 60% of the weights.

Hevy has no delete. `terragrunt run --all destroy` **renames** each routine to
`[destroyed] <title>` and leaves the folders in place. Practise with a throwaway
prefix first (see [Try it](#try-it)).

## Layout

```
terragrunt-week/
├── root.hcl                 # S3 state (use_lockfile), generated provider block
├── workouts/                # the week, once: monday.hcl ... sunday.hcl
├── _envcommon/
│   ├── routine.hcl          # shared by every weekday unit
│   └── folder.hcl           # shared by the folder units
├── modules/
│   ├── routine/             # hevy_routine + exercise template lookups by title
│   └── folder/              # hevy_routine_folder
├── live/
│   ├── prod/                # env.hcl: intensity 1.0
│   │   ├── folder/
│   │   └── monday/ ... sunday/
│   └── deload/              # env.hcl: intensity 0.6, titles prefixed "Deload - "
│       └── (same units)
└── scripts/validate-modules.sh
```

Every weekday unit's `terragrunt.hcl` is the same two `include` blocks.
`_envcommon/routine.hcl` takes the day from the unit's directory name, reads the
exercises from `workouts/<day>.hcl`, and the intensity and title prefix from
`live/<env>/env.hcl`. To change Monday you edit one file and both environments
follow. The routines depend on their environment's `folder` unit for the folder ID.

## The module

`modules/routine` takes `title`, `folder_id`, `notes`, `exercises` (a list of
`{ title, rest_seconds, notes, superset_id, sets }`), `intensity` and `rest_day`.

- Exercises are named by title; the module looks each one up with
  `data "hevy_exercise_template"`, so there are no IDs in the config. A title that
  doesn't match fails the plan with the three closest titles. Use exactly the
  title Hevy shows for the exercise.
- Every `weight_kg` is scaled by `intensity` and rounded to the nearest 2.5 kg with
  `provider::hevy::round_to`, so a 0.6 deload of 80 kg is 47.5 kg, not 48. Sets
  without `weight_kg` (pull ups, planks, rowing) are left alone.
- A set group has `repeat`, so `{ weight_kg = 80, reps = 6, repeat = 3 }` is three
  sets. A set takes `reps` or a `rep_range = { start, end }`.
- `rest_day = true` gives the routine `count = 0`. Sunday uses it: the unit exists,
  its plan is empty, nothing is created in Hevy.

The module doesn't declare the provider; `root.hcl` generates `provider.tf` with
`required_providers { hevy = { source = "graham-m/hevy" } }` and `provider "hevy" {}`
into every unit. The API key comes from `HEVY_API_KEY` in your shell, never from a file.

## The split

| Day | Workout |
|---|---|
| Monday | Push: bench, overhead press, incline dumbbell, lateral raise + pushdown superset |
| Tuesday | Pull: pull ups, barbell row, lat pulldown, face pull, hammer curl |
| Wednesday | Legs: squat, Romanian deadlift, leg press, leg curl, calves |
| Thursday | Upper, lighter and higher reps |
| Friday | Lower: deadlift, lighter squat, leg extension, plank |
| Saturday | Conditioning: rower, kettlebell swings, push ups, mountain climbers |
| Sunday | Rest (`count = 0`) |

## Try it

Setup (provider binary, `~/.terraformrc`, `HEVY_API_KEY`) is in
[TRYING.md](../../TRYING.md). Then:

```sh
cd live/prod
export HEVY_TITLE_PREFIX="tryout - "   # throwaway titles while you practise
export HEVY_LOCAL_STATE=1              # keep state in .local-state/, no S3 bucket
terragrunt run --all plan              # the whole week, folder first
terragrunt run --all apply
terragrunt run --all plan              # no changes
```

`HEVY_TITLE_PREFIX` is added to every routine and folder title;
`HEVY_LOCAL_STATE` swaps the S3 backend for a local one. For real use, set the
`bucket` and `region` placeholders in `root.hcl` (both start with `REPLACE_ME`),
unset both variables, and let Terragrunt create the bucket on first use
(`terragrunt run --all --backend-bootstrap apply`), or create it yourself.

Before the folder exists, `plan` shows the routines with a placeholder folder ID
(the mock output in `_envcommon/routine.hcl`); `apply` runs the folder first and
uses the real one.

Change a lift: edit `workouts/monday.hcl`, run `terragrunt run --all plan`
in `live/prod` and `live/deload`.

## Checks

```sh
terragrunt hcl fmt --check          # run in this directory
terragrunt hcl validate
terraform fmt -check -recursive .
scripts/validate-modules.sh         # terraform validate of the modules against a built provider
```

`scripts/validate-modules.sh` needs a provider build with functions
(`provider::hevy::round_to`) and Go on the PATH, or a directory containing
`terraform-provider-hevy` as its argument. It never talks to Hevy.
