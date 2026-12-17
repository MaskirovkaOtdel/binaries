#!/usr/bin/env bash
# Downloads the Erlang/OTP source tarball, checked against the SHA-256 published with the release.
# Usage: packages/rabbitmq/otp-source.sh <otp version> <file.tar.gz>
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="${1:?usage: otp-source.sh <version> <file>}"; OUT="${2:?usage: otp-source.sh <version> <file>}"

base="https://github.com/erlang/otp/releases/download/OTP-$V"
fetch "$base/otp_src_$V.tar.gz" "$OUT"
check_sha256 "$OUT" "$(fetch_text "$base/SHA256.txt" | awk -v f="otp_src_$V.tar.gz" '$2 == f {print $1}')"
