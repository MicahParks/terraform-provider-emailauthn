resource "emailauthn_webhook_endpoint" "example" {
  project     = emailauthn_project.example.id
  uri         = "https://api.example.com/webhooks/emailauthn"
  event_types = ["user.created", "user.deleted", "sign_in.succeeded"]
}
