data "hevy_exercise_template" "squat" {
  title = "Squat (Barbell)"
}

# Everything logged for the exercise, optionally within a window.
data "hevy_exercise_history" "squat" {
  exercise_template_id = data.hevy_exercise_template.squat.id
  start_date           = "2026-01-01" # optional, a date or an ISO 8601 date-time
  end_date             = "2026-12-31" # optional
}

locals {
  # No history yet (sessions_count = 0): the computed values are null, so
  # fall back to an empty bar.
  last_weight = coalesce(data.hevy_exercise_history.squat.last_top_set_weight_kg, 20)

  # Linear progression: add 2.5 kg after a top set of 5 or more reps.
  next_weight = provider::hevy::progress(
    local.last_weight,
    2.5,
    coalesce(data.hevy_exercise_history.squat.last_top_set_reps, 0) >= 5,
  )
}

output "squat_best_e1rm_kg" {
  value = data.hevy_exercise_history.squat.best_e1rm_kg
}

output "squat_sessions" {
  value = data.hevy_exercise_history.squat.sessions_count
}
