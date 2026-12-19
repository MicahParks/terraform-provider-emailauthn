# terraform-provider-emailauthn: the Terraform and OpenTofu provider for EmailAuthn's management API.

emailauthn_src := env("EMAILAUTHN_SRC", justfile_directory() / ".." / "emailauthn")

# List available recipes.
default:
    @just --list

# Build the provider binary into ./bin.
build:
    go build -o bin/terraform-provider-emailauthn .

# Vet and run the unit tests; acceptance tests are skipped without TF_ACC.
test:
    go vet ./...
    go test ./...

# golangci-lint, then deadcode, which exits 0 on findings, so any output fails.
lint:
    golangci-lint run ./...
    dead="$(deadcode -test ./...)" && test -z "$dead" || { echo "$dead"; exit 1; }

# Run the acceptance tests against a throwaway EmailAuthn built from EMAILAUTHN_SRC, with Postgres 18 in Docker, on 127.0.0.1:3640-3649.
[positional-arguments]
testacc *ARGS:
    EMAILAUTHN_SRC="{{emailauthn_src}}" scripts/testacc.sh "$@"

# Generate docs/ from the schema, examples/, and templates/ with tfplugindocs, reading the schema through OpenTofu or Terraform.
docs:
    scripts/docs.sh

# Copy the management API's schema, proto/emailauthn/admin/v1 and the emailauthn/v1 files it imports, from EMAILAUTHN_SRC.
sync-proto:
    #!/usr/bin/env bash
    set -euo pipefail
    src="{{emailauthn_src}}/proto"
    test -d "$src/emailauthn/admin/v1" || { echo "no $src/emailauthn/admin/v1: set EMAILAUTHN_SRC to an emailauthn checkout"; exit 1; }
    rm -rf proto/emailauthn
    mkdir -p proto/emailauthn/admin/v1 proto/emailauthn/v1
    cp "$src"/emailauthn/admin/v1/*.proto proto/emailauthn/admin/v1/
    todo=(proto/emailauthn/admin/v1/*.proto)
    while ((${#todo[@]})); do
        file="${todo[0]}"
        todo=("${todo[@]:1}")
        for import in $(sed -n 's|^import "\(emailauthn/v1/[^"]*\)";|\1|p' "$file"); do
            if [ ! -f "proto/$import" ]; then
                cp "$src/$import" "proto/$import"
                todo+=("proto/$import")
            fi
        done
    done
    echo "copied $(find proto/emailauthn -name '*.proto' | wc -l) files from $src"

# Regenerate the Connect client in internal/gen from proto/.
gen:
    buf generate
