resource "emailauthn_api_key" "backend" {
  project      = emailauthn_project.example.id
  display_name = "Backend"
  kind         = "secret"
}

resource "emailauthn_api_key" "browser" {
  project      = emailauthn_project.example.id
  display_name = "Web app"
  kind         = "publishable"
}

output "publishable_key" {
  value = nonsensitive(emailauthn_api_key.browser.secret)
}
