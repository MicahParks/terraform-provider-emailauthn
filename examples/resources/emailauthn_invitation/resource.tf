resource "emailauthn_invitation" "ops" {
  project = emailauthn_project.example.id
  email   = "ops@example.com"
  role    = "developer"
}
