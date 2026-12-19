#!/bin/sh
# Build the Linux service and preview in /data/vman. No system package installs.
set -eu
umask 077
cd /data/vman
test "$(pwd -P)" = /data/vman
test -d /data/machines && test ! -L /data/machines && test -w /data/machines
ulimit -c 0
export PATH="$PWD/.build/node/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
export HOME="$PWD/.build/home" TMPDIR="$PWD/.build/tmp"
export TMP="$TMPDIR" TEMP="$TMPDIR" XDG_CACHE_HOME="$PWD/.build/cache"
export XDG_DATA_HOME="$HOME/.local/share" XDG_CONFIG_HOME="$HOME/.config" XDG_STATE_HOME="$HOME/.local/state"
export GOPATH="$PWD/.build/go" GOMODCACHE="$PWD/.build/go/pkg/mod" GOCACHE="$XDG_CACHE_HOME/go" GOTMPDIR="$TMPDIR"
export GOENV=off GOTOOLCHAIN=local CGO_ENABLED=0
export npm_config_cache="$XDG_CACHE_HOME/npm" npm_config_prefix="$PWD/.build/npm" npm_config_update_notifier=false npm_config_audit=false npm_config_fund=false
mkdir -p "$HOME" "$TMPDIR" "$XDG_CACHE_HOME"
npm ci --ignore-scripts
npm run build
npm test
go vet ./...
bash scripts/bundle.sh
go build -trimpath -buildvcs=false -ldflags="-X main.defaultMachinesDir=/data/machines" -o ./vman .
