# Thursday: upper body, lighter and higher rep than Monday and Tuesday.
locals {
  title    = "Thursday - Upper"
  notes    = "Volume day. Stop two reps short of failure."
  rest_day = false

  exercises = [
    {
      title        = "Incline Bench Press (Dumbbell)"
      rest_seconds = 90
      sets = [
        { weight_kg = 30, reps = 10, repeat = 3 },
      ]
    },
    {
      title        = "Seated Cable Row - V Grip (Cable)"
      rest_seconds = 90
      sets = [
        { weight_kg = 60, reps = 10, repeat = 3 },
      ]
    },
    {
      title        = "Overhead Press (Barbell)"
      rest_seconds = 90
      sets = [
        { weight_kg = 40, reps = 10, repeat = 3 },
      ]
    },
    {
      title        = "Pull Up"
      rest_seconds = 90
      sets = [
        { rep_range = { start = 6, end = 10 }, repeat = 3 },
      ]
    },
    {
      title        = "Bicep Curl (Dumbbell)"
      rest_seconds = 60
      superset_id  = 0
      sets = [
        { weight_kg = 14, reps = 12, repeat = 3 },
      ]
    },
    {
      title        = "Triceps Pushdown"
      rest_seconds = 60
      superset_id  = 0
      sets = [
        { weight_kg = 27.5, reps = 12, repeat = 3 },
      ]
    },
  ]
}
