#!/usr/bin/env bash
# Builds the RabbitMQ package for macOS (Apple Silicon): see ../build-unix.sh. Homebrew is
# ignored, so Erlang links only against macOS system libraries; only gpg, which checks
# RabbitMQ's signature, may come from it.
# Usage: packages/rabbitmq/macos/build.sh <version> <out-dir>
#   OTP_VERSION, OPENSSL_VERSION  (required)
set -euo pipefail
export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-13.0}"
GPG="$(command -v gpg)" || { echo "::error::gpg is needed to check RabbitMQ's signature" >&2; exit 1; }
export GPG
# One SDK for everything (see packages/mariadb/macos/build.sh).
export SDKROOT="$(xcrun --sdk macosx --show-sdk-path)"
export PATH="/usr/bin:/bin:/usr/sbin:/sbin"
exec bash "$(dirname "$0")/../build-unix.sh" "$@"
