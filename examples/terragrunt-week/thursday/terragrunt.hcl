include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../routine"
}

inputs = {
  title = "Thursday - Upper Body"
  lifts = [
    { exercise = "Incline Bench Press (Dumbbell)", kg = 22, reps = 10 },
    { exercise = "Lat Pulldown (Cable)", kg = 55, reps = 10 },
    { exercise = "Seated Cable Row - V Grip (Cable)", kg = 50, reps = 12 },
    { exercise = "Triceps Pushdown", kg = 25, reps = 12 },
    { exercise = "Bicep Curl (Dumbbell)", kg = 12, reps = 12 },
  ]
}
