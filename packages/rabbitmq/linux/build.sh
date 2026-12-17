#!/usr/bin/env bash
# Builds the RabbitMQ package for Linux (x64 or arm64, whichever machine it runs on), on the
# oldest Ubuntu LTS Flock supports so it runs on newer ones: see ../build-unix.sh.
# Usage: packages/rabbitmq/linux/build.sh <version> <out-dir>
#   OTP_VERSION, OPENSSL_VERSION  (required)
set -euo pipefail
exec bash "$(dirname "$0")/../build-unix.sh" "$@"
