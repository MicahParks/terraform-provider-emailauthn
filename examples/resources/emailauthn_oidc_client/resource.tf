resource "emailauthn_oidc_client" "web" {
  project                   = emailauthn_project.example.id
  display_name              = "Acme Web"
  kind                      = "confidential"
  redirect_uris             = ["https://app.example.com/oauth/callback"]
  post_logout_redirect_uris = ["https://app.example.com/"]
  allowed_groups            = [emailauthn_group.staff.id]

  # Shown on the hosted sign-in page; uploaded again when the file changes.
  logo_path = "${path.module}/acme.png"

  # Change to rotate the client secret in place.
  secret_version = 1
}

resource "emailauthn_oidc_client" "ios" {
  project       = emailauthn_project.example.id
  display_name  = "Acme iOS"
  kind          = "public"
  redirect_uris = ["com.example.acme:/oauth/callback"]
}
