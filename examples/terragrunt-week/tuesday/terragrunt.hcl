include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../routine"
}

inputs = {
  title = "Tuesday - Lower Body"
  lifts = [
    { exercise = "Squat (Barbell)", kg = 80, reps = 6 },
    { exercise = "Romanian Deadlift (Barbell)", kg = 70, reps = 10 },
    { exercise = "Leg Press (Machine)", kg = 120, reps = 12 },
    { exercise = "Standing Calf Raise (Machine)", kg = 40, reps = 15 },
  ]
}
