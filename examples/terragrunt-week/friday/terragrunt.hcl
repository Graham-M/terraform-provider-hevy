include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../routine"
}

inputs = {
  title = "Friday - Lower Body"
  lifts = [
    { exercise = "Deadlift (Barbell)", kg = 100, reps = 5 },
    { exercise = "Leg Press (Machine)", kg = 120, reps = 12 },
    { exercise = "Seated Leg Curl (Machine)", kg = 40, reps = 12 },
    { exercise = "Leg Extension (Machine)", kg = 45, reps = 12 },
  ]
}
