#!/usr/bin/env bash
# Downloads a file of a RabbitMQ release from GitHub, checked against its detached signature with
# the RabbitMQ release signing key kept next to this script (signing-key.asc, fingerprint
# 0A9A F211 5F46 87BD 2980 3A20 6B73 A36E 6026 DFCA; from github.com/rabbitmq/signing-keys).
# Usage: packages/rabbitmq/fetch.sh <version> <asset name> <file>
#   GPG  the gpg to use (default: the one on PATH)
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="${1:?usage: fetch.sh <version> <asset> <file>}"; NAME="${2:?usage: fetch.sh <version> <asset> <file>}"
OUT="${3:?usage: fetch.sh <version> <asset> <file>}"

url="https://github.com/rabbitmq/rabbitmq-server/releases/download/v$V/$NAME"
fetch "$url" "$OUT"
fetch "$url.asc" "$OUT.asc"
# A keyring of its own with only that key: a signature by any other key doesn't verify.
keyring="$(mktemp -d)"
trap 'rm -rf "$keyring"' EXIT
"${GPG:-gpg}" --batch --quiet --homedir "$keyring" --import "$(dirname "$0")/signing-key.asc"
"${GPG:-gpg}" --batch --quiet --homedir "$keyring" --trust-model always --verify "$OUT.asc" "$OUT" 2>/dev/null \
  || { echo "::error::$NAME: the signature doesn't verify with the RabbitMQ release signing key" >&2; exit 1; }
rm -f "$OUT.asc"
echo "✓ $NAME signed by the RabbitMQ release signing key"
