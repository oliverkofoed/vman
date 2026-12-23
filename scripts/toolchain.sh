#!/bin/bash
# Sourced by install.sh. Keep the toolchain and caches private to this checkout.
export HOME="$build/home" TMPDIR="$build/tmp" XDG_CACHE_HOME="$build/cache"
export TMP="$TMPDIR" TEMP="$TMPDIR" XDG_CONFIG_HOME="$HOME/.config"
export XDG_DATA_HOME="$HOME/.local/share" XDG_STATE_HOME="$HOME/.local/state"
export GOPATH="$build/go" GOMODCACHE="$build/go/pkg/mod" GOCACHE="$build/cache/go"
export GOTMPDIR="$TMPDIR" GOENV=off GOTOOLCHAIN=local CGO_ENABLED=0 GOTELEMETRY=off
export npm_config_cache="$build/cache/npm" npm_config_prefix="$build/npm"
export npm_config_update_notifier=false npm_config_audit=false npm_config_fund=false
mkdir -p "$HOME" "$TMPDIR" "$build/tools" "$build/downloads" "$XDG_CACHE_HOME"
unset GOROOT

fetch_tool() {
    local url=$1 sum=$2 dest="$build/downloads/${1##*/}"
    if ! echo "$sum  $dest" | sha256sum --status -c - 2>/dev/null; then
        echo "Downloading ${url##*/}"
        curl -q --proto '=https' -fsSL --retry 3 "$url" -o "$dest.part"
        echo "$sum  $dest.part" | sha256sum -c -
        mv -f "$dest.part" "$dest"
    fi
}

install_tool() {
    local dir=$1 url=$2 sum=$3 tmp
    if [[ -d "$build/tools/$dir" ]]; then return; fi
    fetch_tool "$url" "$sum"
    tmp=$(mktemp -d "$TMPDIR/tool.XXXXXXXX")
    tar -xf "$build/downloads/${url##*/}" --no-same-owner --strip-components=1 -C "$tmp"
    mv -T "$tmp" "$build/tools/$dir"
}

install_tool go1.26.12 https://go.dev/dl/go1.26.12.linux-amd64.tar.gz \
    625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f
install_tool node22.24.0 https://nodejs.org/dist/v22.24.0/node-v22.24.0-linux-x64.tar.xz \
    d97f6cf3dcda8aac8401ffc168b0e6b6debb387a10816752e40e4bc88de33fa2
export PATH="$build/tools/go1.26.12/bin:$build/tools/node22.24.0/bin:$PATH"

catalog_tools() {
    local base=https://deb.debian.org/debian/pool/main/d
    fetch_tool "$base/debootstrap/debootstrap_1.0.141_all.deb" \
        8c02cb8ad712eb67afb0d23fab175c562804cc97eda70b70cb0f3bc2a21732d7
    fetch_tool "$base/debian-archive-keyring/debian-archive-keyring_2025.1_all.deb" \
        9ea7778e443144ca490668737a8ab22dd3e748bb99e805e22ec055abeb3c7fac
    dpkg-deb -x "$build/downloads/debootstrap_1.0.141_all.deb" "$build/tools"
    dpkg-deb -x "$build/downloads/debian-archive-keyring_2025.1_all.deb" "$build/tools"
    export DEBOOTSTRAP="$build/tools/usr/sbin/debootstrap"
    export DEBOOTSTRAP_DIR="$build/tools/usr/share/debootstrap"
    export VMAN_DEBIAN_KEYS="$build/tools/usr/share/keyrings/debian-archive-keyring.gpg"
}
