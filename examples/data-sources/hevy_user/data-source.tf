# Who am I authenticated as? A quick check that credentials work.
data "hevy_user" "me" {}

output "hevy_username" {
  value = data.hevy_user.me.username
}
