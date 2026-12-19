resource "emailauthn_branding" "example" {
  project      = emailauthn_project.example.id
  product_name = "Acme"
  brand_color  = "#1d4ed8"
  terms_uri    = "https://example.com/terms"
  privacy_uri  = "https://example.com/privacy"
  support_uri  = "https://example.com/support"

  # Uploaded when the file's SHA-256 differs from the stored image's. An empty
  # string removes an image; leaving one out leaves the instance's image alone.
  logo_path      = "${path.module}/logo.png"
  logo_dark_path = "${path.module}/logo-dark.png"
  icon_path      = "${path.module}/icon.png"
}
