#!/usr/bin/env bash
# Downloads the Typesense source of a release (the v<version> tag; published next to the
# binaries we mirror, for the GPL), checked against the SHA-256 pinned for the version in
# versions.json (packages.typesense.source_sha256). A version with no pin fails closed:
# pinning its archive's hash is part of building it first, like raising a build number.
# (github_digest cannot cover this file: a tag archive is never a release asset.)
# Usage: packages/typesense/source.sh <version> <file.tar.gz>
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="${1:?usage: source.sh <version> <file>}"; OUT="${2:?usage: source.sh <version> <file>}"

want="$(jq -r --arg v "$V" '.packages.typesense.source_sha256[$v] // ""' "$(dirname "$0")/../../versions.json")"
[[ -n "$want" ]] || { echo "::error::typesense $V: no pinned source SHA-256 in versions.json (packages.typesense.source_sha256)" >&2; exit 1; }
fetch "https://github.com/typesense/typesense/archive/refs/tags/v$V.tar.gz" "$OUT"
check_sha256 "$OUT" "$want"
