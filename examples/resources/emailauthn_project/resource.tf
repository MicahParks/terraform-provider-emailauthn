resource "emailauthn_project" "example" {
  display_name    = "Acme"
  redirect_uris   = ["https://app.example.com/auth/callback"]
  allowed_origins = ["https://app.example.com"]

  challenge_lifetime    = "15m0s"
  session_idle_lifetime = "168h0m0s"
}

output "issuer" {
  value = emailauthn_project.example.issuer
}
