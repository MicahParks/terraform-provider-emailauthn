variable "resend_api_key" {
  type      = string
  sensitive = true
}

resource "emailauthn_email_provider" "example" {
  project      = emailauthn_project.example.id
  from_address = "auth@mail.example.com"
  from_name    = "Acme"

  resend = {
    api_key = var.resend_api_key
  }
}

output "email_webhook_uri" {
  value = emailauthn_email_provider.example.webhook_uri
}

variable "postmark_server_token" {
  type      = string
  sensitive = true
}

variable "postmark_webhook_password" {
  type      = string
  sensitive = true
}

# Set the same HTTP Basic credentials on the Postmark webhook that posts to webhook_uri.
resource "emailauthn_email_provider" "staging" {
  project      = emailauthn_project.staging.id
  from_address = "auth@staging.example.com"

  postmark = {
    server_token     = var.postmark_server_token
    webhook_username = "emailauthn"
    webhook_password = var.postmark_webhook_password
  }
}
