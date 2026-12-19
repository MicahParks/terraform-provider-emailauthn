#!/usr/bin/env bash
# Runs the acceptance tests against a throwaway EmailAuthn: Postgres 18 in Docker and an instance
# built from EMAILAUTHN_SRC, both on 127.0.0.1, then stops both. Arguments pass to go test. The
# tests reach the database through TESTACC_POSTGRES_CONTAINER for what no API does, such as
# expiring an invitation.
# TESTACC_KEEP=1 keeps the scratch directory, which holds the instance's log, after a pass.
set -euo pipefail

src="${EMAILAUTHN_SRC:?set EMAILAUTHN_SRC to an emailauthn checkout}"
db_port="${TESTACC_DB_PORT:-3640}"
api_port="${TESTACC_API_PORT:-3641}"
cli="${TF_ACC_TERRAFORM_PATH:-$(command -v tofu || command -v terraform || true)}"
if [ -z "$cli" ]; then
	echo "no OpenTofu or Terraform: put tofu on PATH or set TF_ACC_TERRAFORM_PATH" >&2
	exit 1
fi
for port in "$db_port" "$api_port"; do
	if ss -Hltn "sport = :$port" | grep -q .; then
		echo "port $port is in use" >&2
		exit 1
	fi
done

scratch="$(mktemp -d "${TMPDIR:-/tmp}/testacc-emailauthn.XXXXXX")"
container="testacc-emailauthn-$$"
server=""
cleanup() {
	status=$?
	if [ -n "$server" ]; then
		kill "$server" 2>/dev/null || true
		wait "$server" 2>/dev/null || true
	fi
	docker rm -f "$container" >/dev/null 2>&1 || true
	if [ "$status" -eq 0 ] && [ -z "${TESTACC_KEEP:-}" ]; then
		rm -rf "$scratch"
	else
		echo "kept $scratch (the instance's log is emailauthn.log)" >&2
	fi
}
trap cleanup EXIT

echo "building EmailAuthn from $src"
(cd "$src" && go build -o "$scratch/emailauthn" ./cmd/emailauthn)
token_output="$("$scratch/emailauthn" token generate)"
token="$(sed -n 's/^token: *//p' <<<"$token_output")"
digest="$(sed -n 's/^sha256: *//p' <<<"$token_output")"
password="$(head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9')"

echo "starting Postgres 18 on 127.0.0.1:$db_port"
docker run -d --rm --name "$container" \
	-e POSTGRES_PASSWORD="$password" -e POSTGRES_DB=emailauthn \
	-p "127.0.0.1:$db_port:5432" --tmpfs /var/lib/postgresql \
	postgres:18-alpine >/dev/null
for _ in $(seq 1 60); do
	if docker exec "$container" pg_isready -h 127.0.0.1 -U postgres -d emailauthn >/dev/null 2>&1; then break; fi
	sleep 0.5
done

echo "starting EmailAuthn on 127.0.0.1:$api_port"
env -u EMAILAUTHN_SRC \
EMAILAUTHN_MODE=local \
EMAILAUTHN_PUBLIC_URL="http://localhost:$api_port" \
EMAILAUTHN_LISTEN="127.0.0.1:$api_port" \
EMAILAUTHN_DATABASE_URL="postgres://postgres:$password@127.0.0.1:$db_port/emailauthn?sslmode=disable" \
EMAILAUTHN_ENCRYPTION_KEYS="$(head -c 32 /dev/urandom | base64)" \
EMAILAUTHN_ADMINS=admin@example.com \
EMAILAUTHN_LICENSE_FREE=community \
EMAILAUTHN_BOOTSTRAP_TOKEN_SHA256="$digest" \
EMAILAUTHN_SOCIAL_ALLOW_PRIVATE_ISSUERS=true \
EMAILAUTHN_LOG_FORMAT=text \
EMAILAUTHN_LOG_LEVEL=debug \
	"$scratch/emailauthn" >"$scratch/emailauthn.log" 2>&1 &
server=$!
for _ in $(seq 1 120); do
	if curl -fsS "http://127.0.0.1:$api_port/api/healthz" >/dev/null 2>&1; then break; fi
	if ! kill -0 "$server" 2>/dev/null; then
		cat "$scratch/emailauthn.log" >&2
		exit 1
	fi
	sleep 0.5
done
curl -fsS "http://127.0.0.1:$api_port/api/healthz" >/dev/null

echo "running the acceptance tests with $("$cli" version | head -n 1)"
TF_ACC=1 \
TF_ACC_TERRAFORM_PATH="$cli" \
TF_ACC_PROVIDER_NAMESPACE=MicahParks \
EMAILAUTHN_ENDPOINT="http://localhost:$api_port/api" \
EMAILAUTHN_TOKEN="$token" \
TESTACC_PUBLIC_URL="http://localhost:$api_port" \
TESTACC_LOG="$scratch/emailauthn.log" \
TESTACC_POSTGRES_CONTAINER="$container" \
	go test ./internal/provider -count=1 -timeout 60m "$@"
