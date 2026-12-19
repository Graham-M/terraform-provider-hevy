# Every barbell exercise that works the chest.
data "hevy_exercise_templates" "chest_barbell" {
  primary_muscle_group = "chest"
  equipment            = "barbell"
}

# Only your own custom exercises whose title mentions "cable".
data "hevy_exercise_templates" "custom_cable" {
  is_custom      = true
  title_contains = "cable"
}

output "chest_barbell_titles" {
  value = [for t in data.hevy_exercise_templates.chest_barbell.exercise_templates : t.title]
}
