#!/usr/bin/env bash
# Generates docs/ with tfplugindocs from the provider's schema, which OpenTofu or Terraform reads
# from a fresh build through a development override, so no registry is involved. The override
# names the provider registry.terraform.io/hashicorp/emailauthn only because that is an address
# tfplugindocs looks for in a schema file.
set -euo pipefail

cli="${TF_ACC_TERRAFORM_PATH:-$(command -v tofu || command -v terraform || true)}"
if [ -z "$cli" ]; then
	echo "no OpenTofu or Terraform: put tofu on PATH or set TF_ACC_TERRAFORM_PATH" >&2
	exit 1
fi

scratch="$(mktemp -d "${TMPDIR:-/tmp}/docs-emailauthn.XXXXXX")"
trap 'rm -rf "$scratch"' EXIT

go build -o "$scratch/terraform-provider-emailauthn" .
cat >"$scratch/cli.tfrc" <<TFRC
provider_installation {
  dev_overrides {
    "registry.terraform.io/hashicorp/emailauthn" = "$scratch"
  }
  direct {}
}
TFRC
mkdir "$scratch/schema"
cat >"$scratch/schema/main.tf" <<'TF'
terraform {
  required_providers {
    emailauthn = {
      source = "registry.terraform.io/hashicorp/emailauthn"
    }
  }
}
TF
TF_CLI_CONFIG_FILE="$scratch/cli.tfrc" "$cli" -chdir="$scratch/schema" providers schema -json >"$scratch/schema.json" 2>"$scratch/schema.log" || {
	cat "$scratch/schema.log" >&2
	exit 1
}

go tool tfplugindocs generate --provider-name emailauthn --rendered-provider-name EmailAuthn --providers-schema "$scratch/schema.json"
go tool tfplugindocs validate --provider-name emailauthn
