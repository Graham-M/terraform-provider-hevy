# Tuesday: pull.
locals {
  title    = "Tuesday - Pull"
  notes    = "Full hang at the bottom of every pull up."
  rest_day = false

  exercises = [
    {
      title        = "Pull Up"
      rest_seconds = 120
      sets = [
        # Bodyweight: no weight_kg, so intensity leaves it alone.
        { reps = 8, repeat = 4 },
      ]
    },
    {
      title        = "Bent Over Row (Barbell)"
      rest_seconds = 120
      sets = [
        { type = "warmup", weight_kg = 40, reps = 10 },
        { weight_kg = 70, reps = 8, repeat = 3 },
      ]
    },
    {
      title        = "Lat Pulldown (Cable)"
      rest_seconds = 90
      sets = [
        { weight_kg = 55, rep_range = { start = 8, end = 12 }, repeat = 3 },
      ]
    },
    {
      title        = "Face Pull"
      rest_seconds = 60
      sets = [
        { weight_kg = 20, reps = 15, repeat = 3 },
      ]
    },
    {
      title        = "Hammer Curl (Dumbbell)"
      rest_seconds = 60
      sets = [
        { weight_kg = 14, reps = 10, repeat = 3 },
      ]
    },
  ]
}
