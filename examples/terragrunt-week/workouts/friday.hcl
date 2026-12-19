# Friday: lower body, deadlift day.
locals {
  title    = "Friday - Lower"
  notes    = "Reset between reps. No bouncing."
  rest_day = false

  exercises = [
    {
      title        = "Deadlift (Barbell)"
      rest_seconds = 180
      sets = [
        { type = "warmup", weight_kg = 60, reps = 5 },
        { type = "warmup", weight_kg = 100, reps = 3 },
        { weight_kg = 140, reps = 5, repeat = 3 },
      ]
    },
    {
      title        = "Squat (Barbell)"
      rest_seconds = 150
      notes        = "Lighter than Wednesday."
      sets = [
        { weight_kg = 85, reps = 8, repeat = 3 },
      ]
    },
    {
      title        = "Leg Extension (Machine)"
      rest_seconds = 60
      sets = [
        { weight_kg = 55, reps = 12, repeat = 3 },
      ]
    },
    {
      title        = "Plank"
      rest_seconds = 60
      sets = [
        { duration_seconds = 60, repeat = 3 },
      ]
    },
  ]
}
