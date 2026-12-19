# terragrunt-week

A training week with [Terragrunt](https://terragrunt.gruntwork.io): one folder
per training day, each with its own state.

```
terragrunt-week/
├── root.hcl            # provider block + local state, shared by every day
├── routine/main.tf     # one routine: a title and a list of lifts
├── monday/terragrunt.hcl
├── tuesday/terragrunt.hcl
├── thursday/terragrunt.hcl
└── friday/terragrunt.hcl
```

A day is just its title and its lifts:

```hcl
inputs = {
  title = "Monday - Upper Body"
  lifts = [
    { exercise = "Bench Press (Barbell)", kg = 60, reps = 8 },
    { exercise = "Bent Over Row (Barbell)", kg = 50, reps = 10 },
    { exercise = "Overhead Press (Barbell)", kg = 35, reps = 8 },
    { exercise = "Lateral Raise (Dumbbell)", kg = 8, reps = 15 },
  ]
}
```

Rest days have no folder. To add a day, copy one and change the lifts.

```sh
export HEVY_API_KEY=...
terragrunt run --all plan
terragrunt run --all apply
```

State is kept locally in `.state/`. To share it, swap the `remote_state` block
in `root.hcl` for your usual backend (e.g. S3).
