resource "emailauthn_group" "staff" {
  project           = emailauthn_project.example.id
  display_name      = "Staff"
  description       = "Everyone with an example.com address"
  auto_join         = "domains"
  auto_join_domains = ["example.com"]
}
