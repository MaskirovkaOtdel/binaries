#!/usr/bin/env bash
# Builds the RabbitMQ package for macOS or Linux, whichever machine it runs on (called by
# macos/build.sh and linux/build.sh, which set up the compiler's environment): RabbitMQ's own
# generic-unix release (compiled Erlang code, the same on every platform; checked against its
# signature) with the Erlang/OTP runtime it runs on in erlang/, built here from source. Erlang
# links a static OpenSSL and its bundled zlib, and otherwise only system libraries; without the
# applications RabbitMQ doesn't use (as RabbitMQ's own Docker image leaves them out).
# bin/ has RabbitMQ's commands, run with the package's Erlang whatever is on PATH.
# Usage: packages/rabbitmq/build-unix.sh <version> <out-dir>
#   OTP_VERSION      Erlang/OTP to build (required; one this RabbitMQ line supports)
#   OPENSSL_VERSION  OpenSSL to link statically (required)
set -euo pipefail
V="${1:?usage: build.sh <version> <out-dir>}"
OUT="$(mkdir -p "${2:?usage: build.sh <version> <out-dir>}" && cd "$2" && pwd)"
: "${OTP_VERSION:?OTP_VERSION is required}" "${OPENSSL_VERSION:?OPENSSL_VERSION is required}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
case "$(uname -s)" in Darwin) OS=macos ;; *) OS=linux ;; esac
WORK="${WORK_DIR:-$PWD/rabbitmq-work}"
JOBS="$(getconf _NPROCESSORS_ONLN)"

# Absolute: OpenSSL and Erlang are configured with paths below it, from other folders.
WORK="$(mkdir -p "$WORK" && cd "$WORK" && pwd)" && cd "$WORK"
echo "::group::OpenSSL $OPENSSL_VERSION"
bash "$ROOT/scripts/$OS/openssl.sh" "$OPENSSL_VERSION" "$WORK/openssl"
echo "::endgroup::"

echo "::group::Configure Erlang/OTP $OTP_VERSION"
bash "$ROOT/packages/rabbitmq/otp-source.sh" "$OTP_VERSION" otp.tar.gz
rm -rf otp && mkdir otp && tar -C otp --strip-components 1 -xzf otp.tar.gz
cd otp
# Without termcap, erl needs no ncurses (its shell has no line editing then; nothing here uses it).
./configure \
  --with-ssl="$WORK/openssl" --disable-dynamic-ssl-lib --with-ssl-rpath=no \
  --enable-builtin-zlib --without-termcap --disable-sctp \
  --without-javac --without-jinterface --without-odbc --without-wx \
  --without-common_test --without-debugger --without-dialyzer --without-diameter --without-edoc \
  --without-et --without-eunit --without-ftp --without-megaco --without-observer --without-reltool \
  --without-snmp --without-ssh --without-tftp
echo "::endgroup::"

echo "::group::Build Erlang/OTP"
make -j"$JOBS"
rm -rf "$OUT" && mkdir -p "$OUT"
make release RELEASE_ROOT="$OUT/erlang"
cd "$WORK"
echo "::endgroup::"

# OTP's own installation step: bin/ with erl, erlc, escript, epmd and the boot files. erl finds
# its folder from where it is (the nearest parent with erts-<version>), so the package runs from
# any folder; the build folder that Install records as the fallback is taken out again.
erts="$(basename "$OUT"/erlang/erts-*)"
(cd "$OUT/erlang" && ./Install -minimal "$OUT/erlang")
OUT="$OUT" perl -pi -e 's|\Q$ENV{OUT}\E/erlang|/nonexistent|g' "$OUT/erlang/bin/erl" "$OUT/erlang/$erts/bin/erl"
# start and start_erl run an embedded system from a fixed folder: not how RabbitMQ starts.
rm -f "$OUT/erlang/Install" "$OUT"/erlang/bin/start "$OUT"/erlang/bin/start_erl "$OUT/erlang/$erts/bin/start"
if grep -rIl "$OUT" "$OUT/erlang"; then echo "::error::the build folder is left in these files" >&2; exit 1; fi
# Sources, headers, static libraries and examples: nothing runs them.
rm -rf "$OUT/erlang/usr" "$OUT/erlang/misc" "$OUT"/erlang/lib/*/src "$OUT"/erlang/lib/*/examples \
  "$OUT"/erlang/lib/*/c_src "$OUT"/erlang/lib/*/doc "$OUT"/erlang/"$erts"/{src,doc,include,lib,man} \
  "$OUT"/erlang/"$erts"/bin/*.src
find "$OUT/erlang" -name '*.a' -delete
while IFS= read -r -d '' f; do
  case "$(file -b "$f")" in
    ELF*) strip --strip-unneeded "$f" ;;
    # Stripping breaks the signature the linker made, and Apple Silicon runs nothing unsigned.
    Mach-O*) strip -x "$f" 2>/dev/null && codesign --force --sign - "$f" ;;
  esac
done < <(find "$OUT/erlang" -type f \( -perm -u+x -o -name '*.so' \) -print0)

echo "::group::RabbitMQ $V"
bash "$ROOT/packages/rabbitmq/fetch.sh" "$V" "rabbitmq-server-generic-unix-$V.tar.xz" rabbitmq.tar.xz
tar -C "$OUT" --strip-components 1 -xJf rabbitmq.tar.xz
# rabbitmq-env leaves its own folder unquoted in two places, so no command starts from a folder
# with a space in its name, as Flock's on macOS has (~/Library/Application Support). Quoted here;
# LICENSES/rabbitmq/CHANGES.txt says so, for the MPL.
perl -pi -e 's|^(\s*RABBITMQ_SCRIPTS_DIR=)`dirname \$SCRIPT_PATH`|$1`dirname "\$SCRIPT_PATH"`|;
             s|^\. \$\{RABBITMQ_SCRIPTS_DIR\}/rabbitmq-defaults|. "\${RABBITMQ_SCRIPTS_DIR}/rabbitmq-defaults"|' "$OUT/sbin/rabbitmq-env"
[[ "$(grep -c -e 'dirname "\$SCRIPT_PATH"`$' -e '^\. "\${RABBITMQ_SCRIPTS_DIR}/rabbitmq-defaults"$' "$OUT/sbin/rabbitmq-env")" == 2 ]] \
  || { echo "::error::sbin/rabbitmq-env changed upstream: check how it quotes its own folder" >&2; exit 1; }
# RabbitMQ's commands start `erl` from PATH, or from ERL_DIR when that is set.
mkdir -p "$OUT/bin"
for f in "$OUT"/sbin/rabbitmq*; do
  name="$(basename "$f")"
  [[ "$name" == rabbitmq-env || "$name" == rabbitmq-defaults ]] && continue
  cat >"$OUT/bin/$name" <<EOF
#!/bin/sh
# Runs RabbitMQ's $name with the Erlang of this package.
here="\$(cd "\$(dirname "\$0")/.." && pwd -P)"
ERL_DIR="\$here/erlang/bin/" PATH="\$here/erlang/bin:\$PATH" exec "\$here/sbin/$name" "\$@"
EOF
  chmod +x "$OUT/bin/$name"
done
echo "::endgroup::"

mkdir -p "$OUT/LICENSES/rabbitmq" "$OUT/LICENSES/erlang-otp"
mv "$OUT"/LICENSE "$OUT"/LICENSE-* "$OUT/LICENSES/rabbitmq/"
rm -f "$OUT/INSTALL"
cat >"$OUT/LICENSES/rabbitmq/CHANGES.txt" <<NOTE
RabbitMQ $V as released (rabbitmq-server-generic-unix-$V.tar.xz), with one change by Flock:
sbin/rabbitmq-env quotes its own folder in two places (RABBITMQ_SCRIPTS_DIR), so the commands run
from a folder with a space in its name. The changed file is in this package; the build script is
packages/rabbitmq/build-unix.sh in https://github.com/flock-php/binaries.
NOTE
cp otp/LICENSE.txt "$OUT/LICENSES/erlang-otp.txt"
cp otp/LICENSES/* "$OUT/LICENSES/erlang-otp/"
cp "$WORK/openssl/LICENSE.txt" "$OUT/LICENSES/openssl.txt"

"$OUT/erlang/bin/erl" -noshell -eval \
  '[{_, _, SSL}] = crypto:info_lib(), io:format("Erlang/OTP ~s, erts ~s, ~s~n", [erlang:system_info(otp_release), erlang:system_info(version), SSL]), halt().' \
  || { echo "::error::the packaged Erlang doesn't start" >&2; exit 1; }
# Erlang's port mapper starts with the first command and stays: on a port of its own, and gone again.
# Nor does it leave a cookie in the home folder of whoever builds.
export ERL_EPMD_ADDRESS=127.0.0.1 ERL_EPMD_PORT=43698 HOME="$WORK/home"
mkdir -p "$HOME"
"$OUT/bin/rabbitmqctl" version
"$OUT/erlang/bin/epmd" -kill >/dev/null 2>&1 || true
