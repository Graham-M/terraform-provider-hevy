output "id" {
  description = "The routine ID, or null on a rest day."
  value       = one(hevy_routine.this[*].id)
}

output "title" {
  description = "The routine title."
  value       = var.title
}
