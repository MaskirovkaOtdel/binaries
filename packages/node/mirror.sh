#!/usr/bin/env bash
# Mirrors the Node.js archive unchanged. Checked against SHASUMS256.txt, whose signature is
# verified with the Node.js release keys (nodejs/release-keys). Writes node-<version>.json next to
# it: whether the release is LTS, which Flock goes by when it picks the Node.js to install first.
# Usage: packages/node/mirror.sh <version> <platform> <out-file>
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="$1"; PLATFORM="$2"; OUT="$3"

# The release keyring is pinned, by commit and by SHA-256: fetching it from the mutable HEAD
# branch of nodejs/release-keys would let whoever changes that branch decide which keys count
# as a Node.js releaser. Bump both together when upstream rotates its release keys (the Rust
# mirror pins its key the same way, packages/rust/mirror.sh).
KEYRING_COMMIT="aa9c60e03ede6da1e133786ee621a6083b3a5e71"
KEYRING_SHA256="2d5a087531d38843270f5e42961fb930f67f577d9c99028c05afce1c4e2ffe21"

case "$PLATFORM" in
  macos-arm64) name="node-v$V-darwin-arm64.tar.gz" ;;
  windows-x64) name="node-v$V-win-x64.zip" ;;
  linux-x64) name="node-v$V-linux-x64.tar.gz" ;;
  linux-arm64) name="node-v$V-linux-arm64.tar.gz" ;;
esac
tmp="$(mktemp -d)"
base="https://nodejs.org/dist/v$V"
fetch "$base/SHASUMS256.txt" "$tmp/SHASUMS256.txt"
fetch "$base/SHASUMS256.txt.sig" "$tmp/SHASUMS256.txt.sig"
fetch "https://github.com/nodejs/release-keys/raw/$KEYRING_COMMIT/gpg/pubring.kbx" "$tmp/pubring.kbx"
check_sha256 "$tmp/pubring.kbx" "$KEYRING_SHA256"
gpgv --keyring "$tmp/pubring.kbx" "$tmp/SHASUMS256.txt.sig" "$tmp/SHASUMS256.txt"
echo "✓ SHASUMS256.txt signed by a Node.js releaser"
fetch "$base/$name" "$OUT"
check_sha256 "$OUT" "$(awk -v n="$name" '$2 == n {print $1}' "$tmp/SHASUMS256.txt")"
node_release_info "$V" "$(dirname "$OUT")/node-$V.json"
