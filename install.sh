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
  ./install.sh --check [--port PORT]
  ./install.sh [--owner LOGIN] [--port PORT]
  ./install.sh --no-start
  ./install.sh --build-only [--machines-dir DIR]

Default: build, prepare a missing Debian/Ubuntu catalog and start the Tailscale
dashboard in the foreground on port 8443. The first launch needs your personal
Tailscale login. Enable HTTPS in the tailnet first. No systemd changes.
--check        Run preflight only. Combine with --no-start or --build-only
               to check just the prerequisites for that mode.
--no-start     Prepare the installation without starting the dashboard.
--build-only   Rebuild the executable without touching the
               catalog or restarting processes.
--machines-dir Set the compiled default for an existing private directory
               outside the checkout. Only valid with --build-only.
The checkout itself is the installation directory. Data goes in machines/.
HELP
}
mode=start
check_only=false
owner=
custom_machines=
port=8443
while (($#)); do
    case "$1" in
        -h|--help) usage; exit 0 ;;
        --check) check_only=true; shift ;;
        --owner|--port|--machines-dir)
            [[ $# -ge 2 && -n "$2" ]] || die "Missing value for $1"
            case "$1" in
                --owner) owner=$2 ;;
                --machines-dir) custom_machines=$2 ;;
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
if [[ -n $owner && ! $owner =~ ^[^@[:space:]]+@[^@[:space:]]+$ ]]; then die "Invalid owner login"; fi
if [[ -n $custom_machines ]]; then
    [[ $mode == build-only ]] || die "--machines-dir requires --build-only"
    [[ $custom_machines =~ ^/[a-zA-Z0-9_./-]+$ && $custom_machines != / ]] ||
        die "Use a simple absolute machine directory path"
    [[ -d $custom_machines && $(cd -P -- "$custom_machines" && pwd) == "$custom_machines" ]] ||
        die "The machine directory must exist and must not traverse symlinks"
fi
[[ $(uname -sm) == 'Linux x86_64' ]] || die "Requires Linux x86-64"
(( EUID == 0 )) || die "Run as root"
cd -P -- "$(dirname -- "$0")"
root=$PWD
[[ $root =~ ^/[a-zA-Z0-9_./-]+$ && $root != / ]] || die "Use a simple absolute checkout path"
[[ -f go.mod && -x run.sh && -f scripts/toolchain.sh ]] || die "Incomplete VMAN checkout"
build="$root/.build"
machines=${custom_machines:-"$root/machines"}
if [[ $machines != "$root/machines" && ( $machines == "$root" || $machines == "$root/"* ) ]]; then
    die "Use machines/ or a separate directory outside the checkout"
fi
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
tools=(curl tar xz gzip sha256sum flock mktemp stat)
if [[ $mode != build-only && ! -f "$catalog/images.json" ]]; then
    need_catalog=true
    tools+=(python3 dpkg dpkg-deb wget gpgv unshare mount chroot mkfs.ext4)
fi
if [[ $mode == start ]]; then
    tools+=(ip unshare python3)
fi
echo "VMAN preflight ($mode) · $root"
missing=()
for tool in "${tools[@]}"; do command -v "$tool" >/dev/null || missing+=("$tool"); done
(( ${#missing[@]} == 0 )) || die "Missing host tools: ${missing[*]}. No packages were installed."
if $need_catalog; then
    python3 -I -B -c 'from hashlib import file_digest' || die "Catalog builds need Python 3.11+"
    unshare -m --propagation private true || die "Catalog builds require private mount namespaces"
fi

echo "OK    Linux x86-64, root access and required tools"
check_exec() (
    local path=$1 probe
    probe=$(mktemp "$path/.vman-exec.XXXXXXXX") || die "Cannot write to $path"
    trap 'rm -f -- "$probe"' EXIT
    printf '#!/bin/sh\nexit 0\n' > "$probe"
    chmod 700 "$probe"
    "$probe" || die "$path must allow executable files"
)
check_exec "$root"
if [[ -d $build ]]; then check_exec "$build"; fi
if [[ $mode != build-only && -d $machines ]]; then check_exec "$machines"; fi
echo "OK    Writable, executable installation paths"
build_fs=$root
if [[ -d $build ]]; then build_fs=$build; fi
read -r blocks size < <(stat -f -c '%a %S' "$build_fs")
free=$((blocks*size))
echo "INFO  $((free >> 30)) GiB available for building"
if (( free < 1<<30 )); then echo "WARN  Less than 1 GiB of build space available"; fi
if $need_catalog && (( free < 10<<30 )); then
    echo "WARN  A fresh build with both guest images may need up to 10 GiB of workspace"
fi
if [[ $mode == start ]]; then
    python3 -I -B scripts/preflight.py "$port" || die "Resolve the failed checks before starting VMAN"
fi
if $check_only; then
    echo "Preflight passed. No build or server started."
    exit 0
fi
if [[ $mode == start ]]; then
    if [[ ! -f "$machines/vman.db" && -z $owner ]]; then
        [[ -t 0 ]] || die "Supply --owner with your personal Tailscale login"
        read -r -p "Owner's Tailscale login email: " owner
    fi
    if [[ ! -f "$machines/vman.db" ]]; then
        [[ $owner =~ ^[^@[:space:]]+@[^@[:space:]]+$ ]] || die "Invalid owner login"
    fi
fi

mkdir -p "$build"
exec 9>"$build/install.lock"
flock -n 9 || die "Another VMAN build is running"
source scripts/toolchain.sh
echo "Building VMAN in $PWD with default storage at $machines"
npm ci --ignore-scripts
npm run build
npm test
go vet ./...
bash scripts/bundle.sh
stage=$(mktemp -d "$build/install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
revision=$(git rev-parse --verify HEAD 2>/dev/null || true)
version=$(git describe --tags --match 'v[0-9]*' --always --dirty --abbrev=12 2>/dev/null || true)
[[ $revision =~ ^[0-9a-f]{40,64}$ ]] || revision=unknown
[[ $version =~ ^[a-zA-Z0-9._+-]+$ ]] || version=development
go build -trimpath -buildvcs=false -ldflags="-X main.defaultMachinesDir=$machines -X main.buildRevision=$revision -X main.buildVersion=$version" -o "$stage/vman" .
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
