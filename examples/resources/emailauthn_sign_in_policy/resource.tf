# The policy always exists: this adopts it and changes only what is set here.
# Destroying it resets the policy to a new project's defaults.
resource "emailauthn_sign_in_policy" "example" {
  project = emailauthn_project.example.id

  email_preset        = "code_and_link"
  password_enabled    = true
  password_min_length = 12
  passkey_enabled     = true
  mfa                 = "optional"
  mfa_totp            = true
  new_device_notices  = true
}
