#!/bin/bash
# Build a signed-distribution rootfs under an absolute, root-owned staging directory.
set -euo pipefail
umask 022
cd "${1:?staging root}"
export HOME="$PWD" TMPDIR="$PWD" PATH=/usr/local/sbin:/usr/sbin:/usr/bin:/bin
test "$(id -u)" = 0 && test "$PWD" != /
suite=${2:?trixie or noble}
case "$suite" in
trixie) repo=https://deb.debian.org/debian; keys=${VMAN_DEBIAN_KEYS:-/usr/share/keyrings/debian-archive-keyring.gpg};;
noble) repo=https://archive.ubuntu.com/ubuntu; keys="$PWD/ubuntu.gpg"
curl -q -fsSL --retry 3 "$repo/project/ubuntu-archive-keyring.gpg" -o "$keys"
echo "80a36b0a6de2f69f49d2df75ef473ccde121e9e190b9ea01d20a4f63778d5c31  $keys"|sha256sum -c -;;
*) exit 2;;
esac
test -x guest
root=$PWD/$suite
if [ ! -d "$root" ]; then
 unshare -m --propagation private "${DEBOOTSTRAP:-debootstrap}" --variant=minbase --include=openssh-server,systemd-sysv,iproute2,ca-certificates,e2fsprogs,curl,cloud-init,python3,python3-cffi-backend,locales,lsb-release --keyring="$keys" "$suite" "$root" "$repo"
fi
test -x "$root/usr/sbin/sshd"
ts="$PWD/artifacts/tailscale_1.106.6_amd64"
install guest "$root/usr/local/sbin/vman-guest"
install "$ts/tailscaled" "$root/usr/sbin/"
install "$ts/tailscale" "$root/usr/bin/"
install -m644 "$ts/systemd/tailscaled.service" "$root/etc/systemd/system/"
printf 'PORT=41641\nFLAGS=--tun=userspace-networking\n' >"$root/etc/default/tailscaled"
cd "$root"
rm -f etc/ssh/ssh_host_* etc/systemd/system/{multi-user.target.wants/ssh.service,sockets.target.wants/ssh.socket,ssh.service.requires/ssh.socket} var/lib/systemd/random-seed etc/resolv.conf
: > etc/machine-id
echo localhost > etc/hostname
echo '127.0.0.1 localhost' >etc/hosts
cat >etc/ssh/sshd_config.d/00-vman.conf <<'SSH'
PasswordAuthentication no
AuthorizedKeysFile /etc/ssh/vman_keys .ssh/authorized_keys
PermitUserEnvironment VMAN_KEY
SSH
ln -sf /dev/null etc/systemd/system/ssh.socket
ln -sf /dev/null etc/systemd/system/serial-getty@ttyS0.service
mkdir -p etc/systemd/system-generators
ln -sf /dev/null etc/systemd/system-generators/cloud-init-generator
for unit in cloud-init-local cloud-init cloud-init-main cloud-init-network cloud-config cloud-final cloud-init-hotplugd; do
 ln -sf /dev/null "etc/systemd/system/$unit.service"
done
cat >etc/cloud/cloud.cfg.d/99-vman.cfg <<'CLOUD'
datasource_list: [ NoCloud ]
network: {config: disabled}
preserve_hostname: true
ssh_deletekeys: false
ssh_genkeytypes: []
output: {all: ">> /var/log/cloud-init-output.log"}
CLOUD
cat >etc/systemd/system/vman.service <<'UNIT'
[Unit]
Description=VMAN guest setup
After=local-fs.target
Before=ssh.service tailscaled.service

[Service]
Type=notify
NotifyAccess=all
TimeoutStartSec=120
ExecStart=/usr/local/sbin/vman-guest
StandardOutput=journal+console
StandardError=journal+console
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT
ln -sf ../vman.service etc/systemd/system/multi-user.target.wants/vman.service
cd ..
mkfs.ext4 -q -F -d "$root" "$suite.new" 1536M
mv "$suite.new" "$suite.ext4"
sha256sum "$suite.ext4"
