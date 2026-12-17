#!/usr/bin/env bash
# Puts the RabbitMQ package for Windows together from the vendors' own builds: RabbitMQ's Windows
# zip (checked against its signature) with Erlang/OTP's Windows build in erlang/ (checked against
# the SHA-256 GitHub recorded for it), the same OTP release the macOS and Linux packages build.
# Left out of Erlang, as there: documentation, debug files and the applications RabbitMQ doesn't
# use. bin\ has RabbitMQ's commands, run with the package's Erlang whatever ERLANG_HOME says.
# Erlang needs the Visual C++ runtime, as PHP for Windows does; its installer isn't in the package.
# (macOS and Linux build Erlang from source: packages/rabbitmq/build-unix.sh.)
# Usage: packages/rabbitmq/mirror.sh <version> windows-x64 <out-file>
#   OTP_VERSION      Erlang/OTP to bundle (required; one this RabbitMQ line supports)
#   OPENSSL_VERSION  the OpenSSL line whose license goes in (required; Erlang links one statically)
set -euo pipefail
. "$(dirname "$0")/../../scripts/lib.sh"
V="$1"; PLATFORM="$2"; OUT="$3"
: "${OTP_VERSION:?OTP_VERSION is required}" "${OPENSSL_VERSION:?OPENSSL_VERSION is required}"
HERE="$(cd "$(dirname "$0")" && pwd)"

[[ "$PLATFORM" == windows-x64 ]] || { echo "RabbitMQ is only mirrored for Windows" >&2; exit 1; }
tmp="$(mktemp -d)"; dir="$tmp/pkg"; mkdir -p "$dir/erlang" "$tmp/rabbitmq"

otp="otp_win64_$OTP_VERSION.zip"
fetch "https://github.com/erlang/otp/releases/download/OTP-$OTP_VERSION/$otp" "$tmp/$otp"
check_sha256 "$tmp/$otp" "$(github_digest erlang/otp "OTP-$OTP_VERSION" "$otp")"
unpack_zip "$tmp/$otp" "$dir/erlang"
(cd "$dir/erlang" \
  && rm -rf doc usr vc_redist.exe INSTALL.txt installer.sha256 erts-*/doc erts-*/include erts-*/lib erts-*/src \
       lib/*/doc lib/*/src lib/*/examples lib/*/c_src \
       lib/common_test-* lib/debugger-* lib/dialyzer-* lib/diameter-* lib/edoc-* lib/et-* lib/eunit-* \
       lib/ftp-* lib/jinterface-* lib/megaco-* lib/observer-* lib/reltool-* lib/snmp-* lib/ssh-* \
       lib/tftp-* lib/wx-* \
  && find . \( -name '*.pdb' -o -name 'beam.debug.*' -o -name 'otp_test_engine.dll' \) -delete)
[[ -f "$dir/erlang/bin/erl.exe" ]] || { echo "::error::no bin/erl.exe in $otp" >&2; exit 1; }

bash "$HERE/fetch.sh" "$V" "rabbitmq-server-windows-$V.zip" "$tmp/rabbitmq.zip"
unpack_zip "$tmp/rabbitmq.zip" "$tmp/rabbitmq"
mv "$tmp/rabbitmq"/rabbitmq_server-*/* "$dir/"
# RabbitMQ's commands take Erlang from ERLANG_HOME (set for the command only, not for the
# console it was typed in). Not rabbitmq-service: Flock runs the server
# as a process of its own, not as a Windows service.
mkdir "$dir/bin"
for f in "$dir"/sbin/rabbitmq*.bat; do
  name="$(basename "$f")"
  case "$name" in rabbitmq-env.bat | rabbitmq-defaults.bat | rabbitmq-service.bat) continue ;; esac
  printf '@echo off\r\nrem Runs RabbitMQ'"'"'s %s with the Erlang of this package.\r\nsetlocal\r\nfor %%%%I in ("%%~dp0..\\erlang") do set "ERLANG_HOME=%%%%~fI"\r\ncall "%%~dp0..\\sbin\\%s" %%*\r\n' \
    "$name" "$name" >"$dir/bin/$name"
done

mkdir -p "$dir/LICENSES/rabbitmq" "$dir/LICENSES/erlang-otp"
mv "$dir"/LICENSE*.txt "$dir/LICENSES/rabbitmq/"
rm -f "$dir/INSTALL.txt" "$dir/readme-service.txt"
# Erlang's Windows build comes without its license files: from the source of the same release.
bash "$HERE/otp-source.sh" "$OTP_VERSION" "$tmp/otp.tar.gz"
mkdir "$tmp/otp" && tar -C "$tmp/otp" --strip-components 1 -xzf "$tmp/otp.tar.gz" \
  "otp_src_$OTP_VERSION/LICENSE.txt" "otp_src_$OTP_VERSION/LICENSES"
cp "$tmp/otp/LICENSE.txt" "$dir/LICENSES/erlang-otp.txt"
cp "$tmp/otp/LICENSES"/* "$dir/LICENSES/erlang-otp/"
fetch "https://raw.githubusercontent.com/openssl/openssl/openssl-$OPENSSL_VERSION/LICENSE.txt" "$dir/LICENSES/openssl.txt"

pack "$dir" "$OUT"
rm -rf "$tmp"
