include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../routine"
}

inputs = {
  title = "Monday - Upper Body"
  lifts = [
    { exercise = "Bench Press (Barbell)", kg = 60, reps = 8 },
    { exercise = "Bent Over Row (Barbell)", kg = 50, reps = 10 },
    { exercise = "Overhead Press (Barbell)", kg = 35, reps = 8 },
    { exercise = "Lateral Raise (Dumbbell)", kg = 8, reps = 15 },
  ]
}
