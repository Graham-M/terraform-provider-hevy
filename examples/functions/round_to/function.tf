# Round to the nearest 2.5 kg: 101.2 -> 100, 101.3 -> 102.5.
output "working_weight" {
  value = provider::hevy::round_to(provider::hevy::lb_to_kg(225), 2.5) # 102.5
}
