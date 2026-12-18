#!/usr/bin/env bash
# Mirrors the Typesense server binary for macOS and Linux (there is no native Windows build). Typesense
# publishes no checksum file, and the MD5 shipped inside the tarball proves only that the tarball is
# internally consistent, so the tarball itself is checked against the SHA-256 pinned for the version
# and platform in versions.json before anything is extracted; the in-tarball MD5 stays as a second,
# consistency-only check. A version with no pin fails closed.
# Repacked with the GPLv3 license, which the upstream tarball doesn't include.
# Usage: packages/typesense/mirror.sh <version> macos-arm64|linux-x64|linux-arm64 <out-file>
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="$1"; PLATFORM="$2"; OUT="$3"

case "$PLATFORM" in
  macos-arm64) target=darwin-arm64 ;;
  linux-x64) target=linux-amd64 ;;
  linux-arm64) target=linux-arm64 ;;
  *) echo "Typesense has no Windows build" >&2; exit 1 ;;
esac
root="$(cd "$(dirname "$0")/../.." && pwd)"
want="$(jq -r --arg v "$V" --arg t "$target" '.packages.typesense.mirror_sha256[$v][$t] // ""' "$root/versions.json")"
[[ -n "$want" ]] || { echo "::error::typesense $V $target: no pinned SHA-256 in versions.json (packages.typesense.mirror_sha256)" >&2; exit 1; }
tmp="$(mktemp -d)"; dir="$tmp/pkg"; mkdir "$dir"
fetch "https://dl.typesense.org/releases/$V/typesense-server-$V-$target.tar.gz" "$tmp/t.tar.gz"
check_sha256 "$tmp/t.tar.gz" "$want"
tar -C "$dir" -xzf "$tmp/t.tar.gz"
check_md5 "$dir/typesense-server" "$(cut -d' ' -f1 "$dir/typesense-server.md5.txt")"
fetch "https://raw.githubusercontent.com/typesense/typesense/v$V/LICENSE.txt" "$dir/LICENSE.txt"
pack "$dir" "$OUT"
