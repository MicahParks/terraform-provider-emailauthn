variable "google_client_secret" {
  type      = string
  sensitive = true
}

variable "okta_client_secret" {
  type      = string
  sensitive = true
}

resource "emailauthn_social_provider" "google" {
  project       = emailauthn_project.example.id
  slug          = "google"
  kind          = "google"
  client_id     = "1234567890-abc.apps.googleusercontent.com"
  client_secret = var.google_client_secret
}

resource "emailauthn_social_provider" "okta" {
  project       = emailauthn_project.example.id
  slug          = "okta"
  kind          = "oidc"
  display_name  = "Acme SSO"
  client_id     = "0oa1b2c3d4e5f6g7h8i9"
  client_secret = var.okta_client_secret

  oidc = {
    issuer = "https://acme.okta.com"
    scopes = ["profile"]
  }
}

output "google_callback_uri" {
  value = emailauthn_social_provider.google.callback_uri
}
