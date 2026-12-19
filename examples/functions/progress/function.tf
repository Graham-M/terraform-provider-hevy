# Add 2.5 kg when the last session hit its target, otherwise hold.
output "next_weight" {
  value = provider::hevy::progress(100, 2.5, true) # 102.5
}
