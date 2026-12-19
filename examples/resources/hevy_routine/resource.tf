# Exercise templates are looked up by title, so no IDs are written by hand.
# A title that does not match fails the plan with the closest titles.
data "hevy_exercise_template" "bench_press" {
  title = "Bench Press (Barbell)"
}

data "hevy_exercise_template" "incline_press" {
  title = "Incline Bench Press (Dumbbell)"
}

data "hevy_exercise_template" "overhead_press" {
  title = "Overhead Press (Barbell)"
}

data "hevy_exercise_template" "lateral_raise" {
  title = "Lateral Raise (Dumbbell)"
}

data "hevy_exercise_template" "pushdown" {
  title = "Triceps Pushdown"
}

resource "hevy_routine_folder" "weekly" {
  title = "Push Pull Legs"
}

resource "hevy_routine" "push_day" {
  title     = "Push Day"
  folder_id = hevy_routine_folder.weekly.id
  notes     = "Monday. Leave one rep in the tank on everything except the last set."

  exercise {
    exercise_template_id = data.hevy_exercise_template.bench_press.id
    rest_seconds         = 150
    notes                = "Pause on the chest. Elbows tucked."

    set {
      type      = "warmup"
      weight_kg = 40
      reps      = 10
    }
    set {
      type      = "warmup"
      weight_kg = 62.5
      reps      = 5
    }
    set {
      type      = "normal"
      weight_kg = 82.5
      reps      = 6
    }
    set {
      type      = "normal"
      weight_kg = 82.5
      reps      = 6
    }
    set {
      type      = "failure"
      weight_kg = 82.5
      rep_range {
        start = 6
        end   = 8
      }
    }
  }

  exercise {
    exercise_template_id = data.hevy_exercise_template.incline_press.id
    rest_seconds         = 120

    set {
      type      = "normal"
      weight_kg = 28
      rep_range {
        start = 8
        end   = 12
      }
    }
    set {
      type      = "normal"
      weight_kg = 28
      rep_range {
        start = 8
        end   = 12
      }
    }
    set {
      type      = "dropset"
      weight_kg = 20
      reps      = 12
    }
  }

  exercise {
    exercise_template_id = data.hevy_exercise_template.overhead_press.id
    rest_seconds         = 120

    set {
      type      = "normal"
      weight_kg = 45
      reps      = 8
    }
    set {
      type      = "normal"
      weight_kg = 45
      reps      = 8
    }
  }

  # The next two exercises are a superset: they share a superset_id.
  exercise {
    exercise_template_id = data.hevy_exercise_template.lateral_raise.id
    superset_id          = 0
    rest_seconds         = 60

    set {
      type      = "normal"
      weight_kg = 10
      reps      = 15
    }
    set {
      type      = "normal"
      weight_kg = 10
      reps      = 15
    }
    set {
      type      = "normal"
      weight_kg = 10
      reps      = 15
    }
  }

  exercise {
    exercise_template_id = data.hevy_exercise_template.pushdown.id
    superset_id          = 0
    rest_seconds         = 60

    set {
      type      = "normal"
      weight_kg = 32.5
      reps      = 12
    }
    set {
      type      = "normal"
      weight_kg = 32.5
      reps      = 12
    }
    set {
      type      = "normal"
      weight_kg = 32.5
      reps      = 12
    }
  }
}
