data "hevy_exercise_template" "bench" {
  title = "Bench Press (Barbell)"
}

resource "hevy_pinned_note" "bench_cue" {
  exercise_template_id = data.hevy_exercise_template.bench.id
  content              = "Elbows tucked, pause on the chest."
}
