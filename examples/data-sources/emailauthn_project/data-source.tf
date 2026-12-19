data "emailauthn_project" "by_name" {
  display_name = "Acme"
}

output "acme_issuer" {
  value = data.emailauthn_project.by_name.issuer
}
