#!/bin/bash
# Installed alongside the executable. Its location is also the systemd working directory.
set -euo pipefail
umask 077
ulimit -c 0
cd -P -- "$(dirname -- "$0")"
export HOME="$PWD/machines" TMPDIR="$PWD/machines/tmp"
exec "$PWD/vman" serve --dir "$PWD/machines" "$@"
