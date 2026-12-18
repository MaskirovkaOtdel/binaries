#!/usr/bin/env bash
# Fetches the TimescaleDB source of a release tag: the release has no source archive or checksum,
# so the tag is cloned (git checks every object by its hash), its commit compared against the one
# pinned for the version in versions.json (a moved tag fails the build), and the commit printed.
# Usage: packages/timescaledb/source.sh <version> <dir>
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="${1:?usage: source.sh <version> <dir>}"; DIR="${2:?usage: source.sh <version> <dir>}"
rm -rf "$DIR"
git -c advice.detachedHead=false clone --quiet --depth 1 --branch "$V" https://github.com/timescale/timescaledb.git "$DIR"
check_source_commit timescaledb "$V" "$DIR"
git -C "$DIR" rev-parse HEAD
