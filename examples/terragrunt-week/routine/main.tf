# One Hevy routine: a title and a list of lifts, three working sets each.

variable "title" {
  type = string
}

variable "lifts" {
  type = list(object({
    exercise = string
    kg       = number
    reps     = number
  }))
}

data "hevy_exercise_template" "lift" {
  for_each = toset(var.lifts[*].exercise)
  title    = each.value
}

resource "hevy_routine" "this" {
  title = var.title

  dynamic "exercise" {
    for_each = var.lifts
    content {
      exercise_template_id = data.hevy_exercise_template.lift[exercise.value.exercise].id
      rest_seconds         = 90

      dynamic "set" {
        for_each = range(3)
        content {
          type      = "normal"
          weight_kg = exercise.value.kg
          reps      = exercise.value.reps
        }
      }
    }
  }
}
