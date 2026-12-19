# By exact (case-insensitive) title.
data "hevy_exercise_template" "bench" {
  title = "Bench Press (Barbell)"
}

# Or by ID.
data "hevy_exercise_template" "by_id" {
  id = "79D0BB3A"
}

output "bench_type" {
  value = data.hevy_exercise_template.bench.type # e.g. "weight_reps"
}
