# Adds an account that already signs in to the dashboard, or adopts it if it is
# already a member. An address with no account needs an invitation first.
resource "emailauthn_member" "ops" {
  project = emailauthn_project.example.id
  email   = "ops@example.com"
  role    = "admin"
}
