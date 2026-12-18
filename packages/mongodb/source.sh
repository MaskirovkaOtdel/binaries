#!/usr/bin/env bash
# Downloads the MongoDB source of a release (the r<version> tag; published next to the binaries
# we mirror, for the SSPL), checked against the SHA-256 pinned for the version in versions.json
# (packages.mongodb.source_sha256). A version with no pin fails closed: pinning its archive's
# hash is part of building it first, like raising a build number. (github_digest cannot cover
# this file: mongodb/mongo publishes no GitHub release for its server tags, and a tag archive
# is never a release asset.)
# Usage: packages/mongodb/source.sh <version> <file.tar.gz>
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="${1:?usage: source.sh <version> <file>}"; OUT="${2:?usage: source.sh <version> <file>}"

want="$(jq -r --arg v "$V" '.packages.mongodb.source_sha256[$v] // ""' "$(dirname "$0")/../../versions.json")"
[[ -n "$want" ]] || { echo "::error::mongodb $V: no pinned source SHA-256 in versions.json (packages.mongodb.source_sha256)" >&2; exit 1; }
fetch "https://github.com/mongodb/mongo/archive/refs/tags/r$V.tar.gz" "$OUT"
check_sha256 "$OUT" "$want"
