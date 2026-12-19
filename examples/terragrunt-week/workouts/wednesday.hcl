# Wednesday: legs.
locals {
  title    = "Wednesday - Legs"
  notes    = "Below parallel or it doesn't count."
  rest_day = false

  exercises = [
    {
      title        = "Squat (Barbell)"
      rest_seconds = 180
      sets = [
        { type = "warmup", weight_kg = 60, reps = 8 },
        { type = "warmup", weight_kg = 90, reps = 4 },
        { weight_kg = 110, reps = 5, repeat = 4 },
      ]
    },
    {
      title        = "Romanian Deadlift (Barbell)"
      rest_seconds = 120
      sets = [
        { weight_kg = 90, reps = 8, repeat = 3 },
      ]
    },
    {
      title        = "Leg Press (Machine)"
      rest_seconds = 120
      sets = [
        { weight_kg = 180, rep_range = { start = 10, end = 15 }, repeat = 3 },
      ]
    },
    {
      title        = "Seated Leg Curl (Machine)"
      rest_seconds = 90
      sets = [
        { weight_kg = 45, reps = 12, repeat = 3 },
      ]
    },
    {
      title        = "Standing Calf Raise (Machine)"
      rest_seconds = 60
      sets = [
        { weight_kg = 80, reps = 15, repeat = 4 },
      ]
    },
  ]
}
