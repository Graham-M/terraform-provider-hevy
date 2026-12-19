resource "hevy_exercise_template" "zottman_curl" {
  title              = "Zottman Curl"
  exercise_type      = "weight_reps"
  equipment_category = "dumbbell"
  muscle_group       = "biceps"
  other_muscles      = ["forearms"]
}

# Use it in a routine like any other exercise.
resource "hevy_routine" "arms" {
  title = "Arms"

  exercise {
    exercise_template_id = hevy_exercise_template.zottman_curl.id

    set {
      type      = "normal"
      weight_kg = 12.5
      reps      = 10
    }
  }
}
