# Saturday: conditioning. Timed work, so there are no weights to scale.
locals {
  title    = "Saturday - Conditioning"
  notes    = "Easy conversational pace on the rower, then the circuit."
  rest_day = false

  exercises = [
    {
      title        = "Rowing Machine"
      rest_seconds = 0
      sets = [
        { distance_meters = 2000, duration_seconds = 540 },
      ]
    },
    {
      title        = "Kettlebell Swing"
      rest_seconds = 45
      sets = [
        { weight_kg = 24, reps = 15, repeat = 4 },
      ]
    },
    {
      title        = "Push Up"
      rest_seconds = 45
      sets = [
        { reps = 15, repeat = 4 },
      ]
    },
    {
      title        = "Mountain Climber"
      rest_seconds = 45
      sets = [
        { reps = 30, repeat = 4 }, # Hevy logs Mountain Climber as reps_only
      ]
    },
  ]
}
