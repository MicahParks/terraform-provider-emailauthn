---
page_title: "Getting started"
description: |-
  Provision an EmailAuthn project from nothing with the bootstrap token.
---

# Getting started

This configuration provisions a working project on a fresh instance: the project, its sign-in policy, an email provider, a secret key for your backend, an OpenID Connect client for your web app, and a webhook for your app's events.

1. Generate a bootstrap token, and give its SHA-256 to the instance as `EMAILAUTHN_BOOTSTRAP_TOKEN_SHA256`:

   ```shell
   emailauthn token generate
   ```

2. Point the provider at the instance's API and give it the token:

   ```shell
   export EMAILAUTHN_ENDPOINT=https://auth.example.com/api
   export EMAILAUTHN_TOKEN=ea_bt_...
   ```

3. Save the configuration below as `main.tf`, then apply it:

   ```shell
   terraform init
   terraform apply -var app_url=https://app.example.com -var resend_api_key=re_...
   ```

4. Read the secrets your app needs from the outputs:

   ```shell
   terraform output -raw secret_key
   terraform output -raw oidc_client_secret
   ```

Once someone has signed in to the dashboard as an instance admin, unset `EMAILAUTHN_BOOTSTRAP_TOKEN_SHA256` and go on with a personal access token.

Secrets returned once by the API, the secret key, the client secret, and the webhook's signing secret, are kept in state, so store state where only the people who may read those secrets can.

```terraform
# Provisions a working EmailAuthn project from nothing: the project, its
# sign-in policy, an email provider, a secret key for your backend, an OpenID
# Connect client for your web app, and a webhook. Install the provider first:
# https://emailauthn.com/docs/manage/terraform#install
#
#   export EMAILAUTHN_ENDPOINT=https://auth.example.com/api
#   export EMAILAUTHN_TOKEN=ea_bt_…   # the bootstrap token, or a personal access token
#   terraform init
#   terraform apply -var app_url=https://app.example.com -var resend_api_key=re_…

terraform {
  required_providers {
    emailauthn = {
      source = "MicahParks/emailauthn"
    }
  }
}

provider "emailauthn" {}

variable "project_name" {
  type    = string
  default = "My app"
}

variable "app_url" {
  description = "The web app's origin, such as https://app.example.com."
  type        = string
}

variable "from_address" {
  description = "The address sign-in email comes from, on a domain your provider has verified."
  type        = string
  default     = "auth@example.com"
}

variable "resend_api_key" {
  type      = string
  sensitive = true
}

resource "emailauthn_project" "app" {
  display_name    = var.project_name
  redirect_uris   = ["${var.app_url}/auth/callback"]
  allowed_origins = [var.app_url]
}

resource "emailauthn_sign_in_policy" "app" {
  project          = emailauthn_project.app.id
  email_preset     = "code_and_link"
  passkey_enabled  = true
  mfa              = "optional"
  mfa_totp         = true
  security_notices = true
}

resource "emailauthn_email_provider" "app" {
  project      = emailauthn_project.app.id
  from_address = var.from_address
  from_name    = var.project_name

  resend = {
    api_key = var.resend_api_key
  }
}

resource "emailauthn_api_key" "backend" {
  project      = emailauthn_project.app.id
  display_name = "Backend"
  kind         = "secret"
}

resource "emailauthn_oidc_client" "web" {
  project                   = emailauthn_project.app.id
  display_name              = var.project_name
  kind                      = "confidential"
  redirect_uris             = ["${var.app_url}/oauth/callback"]
  post_logout_redirect_uris = ["${var.app_url}/"]
}

resource "emailauthn_webhook_endpoint" "app" {
  project     = emailauthn_project.app.id
  uri         = "${var.app_url}/webhooks/emailauthn"
  event_types = ["user.created", "user.deleted"]
}

output "issuer" {
  value = emailauthn_project.app.issuer
}

output "oidc_client_id" {
  value = emailauthn_oidc_client.web.client_id
}

output "oidc_client_secret" {
  value     = emailauthn_oidc_client.web.client_secret
  sensitive = true
}

output "secret_key" {
  value     = emailauthn_api_key.backend.secret
  sensitive = true
}

output "webhook_secret" {
  value     = emailauthn_webhook_endpoint.app.secret
  sensitive = true
}

output "email_provider_webhook_uri" {
  description = "Register this with Resend for delivery events."
  value       = emailauthn_email_provider.app.webhook_uri
}
```
