variable "turnstile_secret" {
  type      = string
  sensitive = true
}

resource "emailauthn_abuse_rules" "example" {
  project                       = emailauthn_project.example.id
  challenges_per_email_per_hour = 5
  block_disposable_emails       = true
  blocked_email_domains         = ["spam.example"]

  captcha_provider = "turnstile"
  captcha_site_key = "0x4AAAAAAA0000000000000"
  captcha_secret   = var.turnstile_secret
}
