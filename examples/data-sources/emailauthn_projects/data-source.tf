data "emailauthn_projects" "all" {}

output "project_names" {
  value = [for p in data.emailauthn_projects.all.projects : p.display_name]
}
