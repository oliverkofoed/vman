#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .build/artifacts static/runtime
dest=$PWD/static/runtime
cd .build/artifacts
get(){
 if [ ! -f "$1" ] || ! (echo "$2  $1" | sha256sum --status -c -); then
  curl -q -fsSL --retry 3 "$3" -o "$1"
  echo "$2  $1" | sha256sum -c -
 fi
}
get fc.tgz 400ed33374acad0ab938d0462bfcc4b86a972ea0ae36c8caaab2cf9dc9df5d4a https://github.com/firecracker-microvm/firecracker/releases/download/v1.19.0/firecracker-v1.19.0-x86_64.tgz
get kernel e20e46d0c36c55c0d1014eb20576171b3f3d922260d9f792017aeff53af3d4f2 https://s3.amazonaws.com/spec.ccfc.min/firecracker-ci/v1.15/x86_64/vmlinux-6.1.155
get cloudflared 758796d8fdea3c095a6899865e50a7a80b99d12d63a6e0e881ac14dcb1da51c2 https://github.com/cloudflare/cloudflared/releases/download/2026.12.2/cloudflared-linux-amd64
get ts.tgz c5913f5e0ffe507759df6bdc318c6668b808dd798dd48ccdb085403c3b702eb7 https://pkgs.tailscale.com/stable/tailscale_1.106.6_amd64.tgz
tar -xzf ts.tgz
tar -xzf fc.tgz
install release-v1.19.0-x86_64/firecracker-v*64 "$dest/firecracker"
install release-v1.19.0-x86_64/jailer-v*64 "$dest/jailer"
install kernel "$dest/vmlinux"
install cloudflared "$dest/"
