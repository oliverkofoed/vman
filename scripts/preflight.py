"""Local checks for the Linux installer. No downloads or persistent resources."""

import fcntl
import ipaddress
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile


def command(*args):
    result = subprocess.run(args, capture_output=True, text=True, timeout=10)
    if result.returncode:
        raise RuntimeError(result.stderr.strip() or f"{args[0]} failed")
    return result.stdout.strip()


def check_kvm():
    with open("/dev/kvm", "rb+", buffering=0) as kvm:
        if fcntl.ioctl(kvm, 0xAE00) != 12:  # KVM_GET_API_VERSION
            raise RuntimeError("VMAN requires KVM API version 12")
        os.close(fcntl.ioctl(kvm, 0xAE01, 0))  # KVM_CREATE_VM, no guest or vCPUs
    return "KVM API 12 and VM creation"


def check_tap():
    # The TAP disappears when this private network namespace exits.
    command("unshare", "--net", "--", "sh", "-ec",
            "ip tuntap add dev tap0 mode tap user 200001 && ip link set tap0 up")
    return "TAP creation inside an isolated network namespace"


def dashboard_address(status):
    if status.get("BackendState") != "Running":
        raise RuntimeError("join this server to Tailscale first")
    node = status.get("Self") or {}
    name = node.get("DNSName", "").rstrip(".")
    addresses = node.get("TailscaleIPs") or []
    ipv4 = next((ip for ip in addresses if ipaddress.ip_address(ip)
                 in ipaddress.ip_network("100.64.0.0/10")), None)
    if not name or not ipv4:
        raise RuntimeError("check the host's Tailscale IPv4 address and MagicDNS")
    if name not in (status.get("CertDomains") or []):
        raise RuntimeError(f"enable Tailscale HTTPS certificates for {name}")
    return name, ipv4


def check_dashboard(port):
    status = command("curl", "-q", "--noproxy", "*", "--max-time", "5", "-fsS",
                     "--unix-socket", "/var/run/tailscale/tailscaled.sock",
                     "http://local-tailscaled.sock/localapi/v0/status?peers=false")
    name, ip = dashboard_address(json.loads(status))
    # Bind the same address as the controller without opening a listener.
    with socket.socket() as sock:
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            sock.bind((ip, port))
        except OSError as err:
            raise RuntimeError(f"cannot bind {ip}:{port} ({err.strerror}). "
                               "Choose --port or use ./build.sh for an upgrade.") from err
    return f"Tailscale HTTPS enabled and {ip}:{port} available for {name}"


def check_storage(root):
    machines = root / "machines"
    if (machines / "vman.db").exists() and not (machines / "master.key").is_file():
        raise RuntimeError("existing vman.db has no master.key. Restore the matching key first.")
    if len(os.fsencode(machines / "runtime.sock")) >= 108:
        raise RuntimeError("checkout path is too long for runtime.sock")
    path = machines if machines.is_dir() else root
    fs = os.statvfs(path)
    free = fs.f_bavail * fs.f_frsize
    if free < 4 << 30:
        raise RuntimeError(f"{path} has less than 4 GiB available for VMAN")
    kind = command("stat", "-f", "-c", "%t", path)
    name = {"ef53": "ext4", "58465342": "XFS"}.get(kind)
    if not name:
        name = command("stat", "-f", "-c", "%T", path)
        print(f"WARN  {name} has no VMAN guaranteed disk support. Select thin disks explicitly.")
    else:
        try:
            with tempfile.TemporaryFile(dir=path) as f:
                os.posix_fallocate(f.fileno(), 0, 1 << 20)
                if os.fstat(f.fileno()).st_blocks * 512 < 1 << 20:
                    raise RuntimeError("allocated fewer blocks than requested")
        except (OSError, RuntimeError) as err:
            print(f"WARN  Disk preallocation failed ({err}). Guaranteed disks may fail.")
    return f"{name} storage, {free / (1 << 30):.1f} GiB available"


def main(port):
    failures = 0
    for label, probe in [
        ("Storage", lambda: check_storage(Path.cwd())),
        ("Virtualization", check_kvm),
        ("Guest networking", check_tap),
        ("Dashboard", lambda: check_dashboard(port)),
    ]:
        try:
            print("OK   ", probe())
        except (OSError, RuntimeError, ValueError, subprocess.TimeoutExpired) as err:
            print(f"FAIL  {label} — {err}")
            failures += 1
    return int(bool(failures))


if __name__ == "__main__":
    sys.exit(main(int(sys.argv[1])))
