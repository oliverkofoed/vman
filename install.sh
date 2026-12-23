#!/bin/bash
# Install from a trusted checkout in the installation directory.
set -euo pipefail
umask 077
ulimit -c 0
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
die() { echo "VMAN: $*" >&2; exit 1; }
usage() {
    cat <<'HELP'
Run as root from a trusted Git checkout in /vman.
  ./install.sh [--owner LOGIN] [--port PORT]
  ./install.sh --no-start
  ./install.sh --build-only

Default: build, prepare a missing Debian/Ubuntu catalog and start the Tailscale
dashboard in the foreground on port 8443. The first launch needs your personal
Tailscale login. Enable HTTPS in the tailnet first. No systemd changes.
--no-start     Prepare the installation without starting the dashboard.
--build-only   Rebuild the executable without touching the
               catalog or restarting processes.
The checkout itself is the installation directory. Data goes in machines/.
HELP
}
mode=start
owner=
port=8443
while (($#)); do
    case "$1" in
        -h|--help) usage; exit 0 ;;
        --owner|--port)
            [[ $# -ge 2 && -n "$2" ]] || die "Missing value for $1"
            case "$1" in
                --owner) owner=$2 ;;
                --port) port=$2 ;;
            esac
            shift 2 ;;
        --no-start|--build-only)
            [[ $mode == start ]] || die "Choose only one installation mode"
            mode=${1#--}; shift ;;
        *) die "Unknown option $1. See --help." ;;
    esac
done
[[ $port =~ ^[1-9][0-9]{0,4}$ && $port -le 65535 ]] || die "Invalid HTTPS port"
[[ $(uname -sm) == 'Linux x86_64' ]] || die "Requires Linux x86-64"
(( EUID == 0 )) || die "Run as root"
cd -P -- "$(dirname -- "$0")"
root=$PWD
[[ $root =~ ^/[a-zA-Z0-9_./-]+$ && $root != / ]] || die "Use a simple absolute checkout path"
[[ -f go.mod && -x run.sh && -f scripts/toolchain.sh ]] || die "Incomplete VMAN checkout"
build="$root/.build"
machines="$root/machines"
catalog="$machines/catalog"

# The executable and launch helpers run as root. Never follow a redirected
# installation or run a build from a checkout writable by other users.
for dir in "$root" "$build" "$machines" "$catalog"; do
    [[ ! -L "$dir" ]] || die "Unexpected symlink at $dir"
    if [[ -e "$dir" ]]; then
        [[ -d "$dir" && -O "$dir" ]] || die "$dir must be a root-owned directory"
        perms=$(stat -c %a "$dir")
        (( (8#$perms & 022) == 0 )) || die "$dir must not be writable by group or others"
        if [[ $dir == "$machines" || $dir == "$build" ]]; then
            (( (8#$perms & 077) == 0 )) || die "$dir must be private (mode 0700)"
        fi
    fi
done
[[ ! -L "$root/vman" && ! -d "$root/vman" ]] || die "Expected $root/vman to be a regular file"
need_catalog=false
tools=(curl tar xz gzip sha256sum flock)
if [[ $mode != build-only && ! -f "$catalog/images.json" ]]; then
    need_catalog=true
    tools+=(python3 dpkg dpkg-deb wget gpgv unshare mount chroot mkfs.ext4)
fi
if [[ $mode == start ]]; then
    tools+=(ip)
    [[ -c /dev/kvm && -c /dev/net/tun ]] || die "VMs require /dev/kvm and /dev/net/tun"
    [[ -S /var/run/tailscale/tailscaled.sock ]] || die "Join the host to Tailscale or use --no-start"
    if [[ ! -f "$machines/vman.db" && -z $owner ]]; then
        [[ -t 0 ]] || die "Supply --owner with your personal Tailscale login"
        read -r -p "Owner's Tailscale login email: " owner
    fi
    if [[ -n $owner || ! -f "$machines/vman.db" ]]; then
        [[ $owner =~ ^[^@[:space:]]+@[^@[:space:]]+$ ]] || die "Invalid owner login"
    fi
fi
missing=()
for tool in "${tools[@]}"; do command -v "$tool" >/dev/null || missing+=("$tool"); done
(( ${#missing[@]} == 0 )) || die "Missing host tools: ${missing[*]}. No packages were installed."
if $need_catalog; then
    python3 -c 'import hashlib; assert hasattr(hashlib, "file_digest")' || die "Catalog builds need Python 3.11+"
    unshare -m --propagation private true || die "Catalog builds require private mount namespaces"
fi

mkdir -p "$build"
exec 9>"$build/install.lock"
flock -n 9 || die "Another VMAN build is running"
source scripts/toolchain.sh
echo "Building VMAN in $PWD"
npm ci --ignore-scripts
npm run build
npm test
go vet ./...
bash scripts/bundle.sh
stage=$(mktemp -d "$build/install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
go build -trimpath -buildvcs=false -ldflags="-X main.defaultMachinesDir=$machines" -o "$stage/vman" .
if [[ $mode != build-only ]]; then
    mkdir -p "$machines/tmp"
    if $need_catalog; then
        echo "Building Debian 13 and Ubuntu 24.04 guest images"
        catalog_tools
        bash scripts/catalog.sh "$catalog"
    else
        echo "Keeping existing catalog at $catalog"
    fi
fi

# Atomic replacement lets a running controller and runtime keep their old inode.
chmod 700 "$stage/vman"
mv -Tf "$stage/vman" "$root/vman"
rmdir "$stage"
trap - EXIT
exec 9>&-
echo "Installed $root/vman. See $root/readme.txt."
if [[ $mode == start ]]; then
    "$root/vman" doctor --dir "$machines"
    args=(--port "$port")
    if [[ -n "$owner" ]]; then args+=(--owner "$owner"); fi
    exec "$root/run.sh" "${args[@]}"
fi
