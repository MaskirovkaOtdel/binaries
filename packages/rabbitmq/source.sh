#!/usr/bin/env bash
# Downloads the RabbitMQ source of a release (with the libraries it bundles, in deps/), checked
# against its signature; published next to the packages for the MPL. Upstream's archive is
# .tar.xz: the same tar, compressed with gzip.
# Usage: packages/rabbitmq/source.sh <version> <file.tar.gz>
set -euo pipefail
V="${1:?usage: source.sh <version> <file>}"; OUT="${2:?usage: source.sh <version> <file>}"

tmp="$(mktemp -d)"
bash "$(dirname "$0")/fetch.sh" "$V" "rabbitmq-server-$V.tar.xz" "$tmp/source.tar.xz"
xz -dc "$tmp/source.tar.xz" | gzip -9 >"$OUT"
rm -rf "$tmp"
