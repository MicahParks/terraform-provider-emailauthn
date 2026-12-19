# terraform-provider-emailauthn

The Terraform and OpenTofu provider for [EmailAuthn](https://emailauthn.com), email authentication you run yourself. It manages an instance's projects and everything in them through the management API: sign-in policy, API keys, the email provider, branding, abuse rules, webhooks, social sign-in providers, groups, dashboard members and invitations, and OpenID Connect clients.

## Install

The provider is in no registry yet. Build it from source, with Go 1.27 or later, into the directory where Terraform [looks for providers](https://developer.hashicorp.com/terraform/cli/config/config-file#implied-local-mirror-directories) on this machine:

```shell
git clone https://github.com/MicahParks/terraform-provider-emailauthn.git
cd terraform-provider-emailauthn
go build -o ~/.terraform.d/plugins/registry.terraform.io/micahparks/emailauthn/0.0.1/$(go env GOOS)_$(go env GOARCH)/terraform-provider-emailauthn .
```

For OpenTofu, write `registry.opentofu.org` in place of `registry.terraform.io`. The version, `0.0.1`, is yours to choose. Give a later build a higher one and run `terraform init -upgrade`: the lock file holds the checksum of the build it chose.

A configuration then requires it as usual:

```terraform
terraform {
  required_providers {
    emailauthn = {
      source = "MicahParks/emailauthn"
    }
  }
}
```

## Authentication

The provider needs the instance's API base URL, its public URL followed by `/api`, and a token:

- **The bootstrap token** (`ea_bt_…`) acts as an instance admin. `emailauthn token generate` prints one and its SHA-256, which the instance reads from `EMAILAUTHN_BOOTSTRAP_TOKEN_SHA256`. It provisions an instance before anyone signs in; unset the variable once an instance admin has.
- **A personal access token** (`ea_pat_…`) acts as the dashboard account that created it, with its role in each project.

```shell
export EMAILAUTHN_ENDPOINT=https://auth.example.com/api
export EMAILAUTHN_TOKEN=ea_bt_...
```

Both can be set in the provider block as `endpoint` and `token` instead; keep the token in a variable or the environment, not in the configuration.

## Example

```terraform
provider "emailauthn" {}

resource "emailauthn_project" "app" {
  display_name    = "My app"
  redirect_uris   = ["https://app.example.com/auth/callback"]
  allowed_origins = ["https://app.example.com"]
}

resource "emailauthn_api_key" "backend" {
  project      = emailauthn_project.app.id
  display_name = "Backend"
  kind         = "secret"
}

resource "emailauthn_oidc_client" "web" {
  project       = emailauthn_project.app.id
  display_name  = "My app"
  kind          = "confidential"
  redirect_uris = ["https://app.example.com/oauth/callback"]
}
```

[`examples/starter`](examples/starter/main.tf) provisions a complete project from nothing, and [`docs/`](docs/index.md) describes every resource and data source.

Every resource's `id` is its management API resource name, such as `projects/{project}/apiKeys/{api_key}`, and every resource imports by it:

```shell
terraform import emailauthn_api_key.backend projects/{project}/apiKeys/{api_key}
```

### Resets

A project's sign-in policy, branding, and abuse rules always exist. Their resources adopt the current settings and change only the attributes you set, and destroying one resets it to a new project's defaults, settings Terraform never managed included; the branding's reset also deletes its logos. To stop managing one without a reset, `terraform state rm` it.

### Etags

The project, sign-in policy, branding, abuse rules, email provider, webhook endpoints, social providers, groups, OIDC clients, and members keep a computed `etag`, the instance's version of what Terraform last read, and send it with every change. If the resource changed after the plan read it, say between `terraform plan -out` and `terraform apply`, the instance refuses the write instead of overwriting the change, and the apply fails saying it changed outside Terraform since the last refresh. Run the plan again to see the change, then apply. The provider retries a request the instance did not answer, and if the first attempt had been applied, the retry is refused the same way: the error says the first attempt may have made the change, and a new plan shows what is left.

### Logos

The branding's `logo_path`, `logo_dark_path`, and `icon_path`, and an OIDC client's `logo_path`, upload local PNG or JPEG files:

```terraform
resource "emailauthn_branding" "app" {
  project   = emailauthn_project.app.id
  logo_path = "${path.module}/logo.png"
  icon_path = "${path.module}/icon.png"
}

resource "emailauthn_oidc_client" "web" {
  project       = emailauthn_project.app.id
  display_name  = "My app"
  kind          = "confidential"
  redirect_uris = ["https://app.example.com/oauth/callback"]
  logo_path     = "${path.module}/logo.png"
}
```

The plan reads each file, checks it against the instance's limits (at most 512 KB and 4000 pixels a side; the icon a square PNG of 32 to 512 pixels), and compares its SHA-256 with the stored image's (`logo_sha256` and its siblings), so a changed file, or an image replaced outside Terraform, is uploaded again. An empty string removes the image; leaving the attribute out leaves the instance's image alone.

## Development

| Command | Does |
| --- | --- |
| `just build` | builds the provider into `bin/` |
| `just test` | `go vet` and the unit tests |
| `just lint` | `golangci-lint` and `deadcode` |
| `just testacc` | the acceptance tests against a throwaway instance: Postgres 18 in Docker and EmailAuthn built from `EMAILAUTHN_SRC` (default `../emailauthn`), on 127.0.0.1 ports 3640 and 3641, with OpenTofu or Terraform from `PATH` or `TF_ACC_TERRAFORM_PATH` |
| `just docs` | regenerates `docs/` from the schema, `examples/`, and `templates/` |
| `just sync-proto` | copies the management API's `.proto` files from `EMAILAUTHN_SRC` |
| `just gen` | regenerates the Connect client in `internal/gen/` |

A release is built by GoReleaser from `.goreleaser.yml` in the layout the Terraform Registry reads, its checksums signed with the GPG key `GPG_FINGERPRINT` names, unlocked with `GPG_PASSPHRASE`.

## License

Apache-2.0, copyright Hypoxia, LLC. See [LICENSE](LICENSE).
