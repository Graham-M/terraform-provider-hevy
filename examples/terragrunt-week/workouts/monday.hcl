# Monday: push. Weights are the 100% numbers; live/<env>/env.hcl scales them.
locals {
  title    = "Monday - Push"
  notes    = "Leave one rep in the tank except on the last set."
  rest_day = false

  exercises = [
    {
      title        = "Bench Press (Barbell)"
      rest_seconds = 150
      notes        = "Pause on the chest."
      sets = [
        { type = "warmup", weight_kg = 40, reps = 10 },
        { type = "warmup", weight_kg = 60, reps = 5 },
        { weight_kg = 80, reps = 6, repeat = 3 },
      ]
    },
    {
      title        = "Overhead Press (Barbell)"
      rest_seconds = 120
      sets = [
        { weight_kg = 45, reps = 8, repeat = 3 },
      ]
    },
    {
      title        = "Incline Bench Press (Dumbbell)"
      rest_seconds = 90
      sets = [
        { weight_kg = 28, rep_range = { start = 8, end = 12 }, repeat = 3 },
      ]
    },
    {
      title        = "Lateral Raise (Dumbbell)"
      rest_seconds = 60
      superset_id  = 0
      sets = [
        { weight_kg = 10, reps = 15, repeat = 3 },
      ]
    },
    {
      title        = "Triceps Pushdown"
      rest_seconds = 60
      superset_id  = 0
      sets = [
        { weight_kg = 30, reps = 12, repeat = 3 },
      ]
    },
  ]
}
