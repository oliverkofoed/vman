# VMAN operator guide

[Quick start](../README.md) · [Installation](#install-from-a-git-checkout) · [Dashboard access](#start-the-installed-linux-build) · [Updates and restarts](#restarts-and-host-startup) · [Accounts](#configure-an-account) · [Diagnostics](#server-diagnostics) · [CPU modes](#cpu-modes) · [Networking](#networking) · [API](#api-and-agents) · [Guest operations](#guest-operations) · [Storage](#storage-and-images)

This is an early implementation for a trusted group. The KVM suite exercises Debian and Ubuntu boots, SSH, isolation, snapshots, disk persistence and lifecycle. Provider contract tests use local responses. Verify real Tailscale enrollment, certificate issuance and Cloudflare routing in your environment before adding accounts. Review the pinned kernel, dependencies and isolation for your threat model before hosting untrusted workloads.

## Install from a Git checkout

On a trusted Linux x86-64 server, use a root-owned checkout on an executable filesystem. For the default dashboard, join the server to Tailscale, enable [MagicDNS and HTTPS certificates](https://tailscale.com/docs/how-to/set-up-https-certificates) and allow access to TCP 8443 from your personal device.

```sh
sudo git clone https://github.com/oliverkofoed/vman.git /vman
sudo /vman/install.sh
```

To check a new host without downloading or installing anything, run `sudo /vman/install.sh --check`. The default installation runs these checks automatically before building. The checks use temporary files in the checkout, an empty KVM instance and a TAP device inside a disposable network namespace. They check storage, host Tailscale HTTPS configuration and whether the dashboard can bind to its address. They do not issue certificates, contact package mirrors or verify access from a second tailnet. An occupied dashboard port fails the startup check. For a running installation use `sudo /vman/install.sh --check --build-only` to check just the build prerequisites.

Enter your personal Tailscale login email at the prompt. The installer downloads pinned build tools into the checkout, runs the test suite, builds the binary and prepares Debian and Ubuntu images. It starts the dashboard in the foreground. Open the full HTTPS name it prints. The Tailscale daemon supplies the dashboard certificate, so this mode needs no `certs/` directory or login code. Connect guest tailnets separately in Settings.

The checkout is the installation directory. The binary is `/vman/vman`, VM data lives under `/vman/machines/` and temporary build files live in `/vman/.build/`. [readme.txt](../readme.txt) is the quick guide on the server. An alternative absolute checkout path works too. Keep this tree under trusted administration and build from reviewed source. **Never run `git clean -fdx` here or delete the checkout to reinstall.** Git ignores the data directory, and destructive cleanup can erase every guest.

Use Debian 13 or Ubuntu 24.04 with Git, Bash, curl, GNU tar, xz, gzip, util-linux and standard coreutils. The default startup checks require Python 3, KVM, TAP and iproute2. Creating a missing catalog also needs Python 3.11+, dpkg, wget, gpgv, e2fsprogs, chroot and mount namespaces. The installer checks prerequisites and leaves system packages and services alone. Allow up to 10 GiB of workspace for a first build with both guest images, plus room for guest disks and the host reserve.

| Command from `/vman` as root | Result |
| --- | --- |
| `./install.sh --owner you@example.com --port 9443` | Install and start with an explicit login and port. |
| `./install.sh --no-start` | Build and prepare a missing catalog without starting a server. Useful for other dashboard modes. |
| `./run.sh` | Start manually with the saved owner. Repeat custom launch flags as needed. |
| `./build.sh` | Test and atomically replace the binary, preserving the existing catalog, VM data and running processes. |

For a source update, review `git status`, pull with `git pull --ff-only` and run `./build.sh`. Restart only the controller for dashboard updates. See [Restarts and host startup](#restarts-and-host-startup) for runtime upgrades and systemd. Enabling startup in Settings takes effect at the next boot.

### Rebuild with an existing external machine directory

For a checkout at `/data/vman` with VM data already at `/data/machines`, run the following as root.

```sh
cd /data/vman
./build.sh --machines-dir /data/machines
./vman doctor
```

Repeat the flag on **every rebuild** to keep this compiled default. Supply an existing private, root-owned directory (mode 0700) using its absolute path without symlinks. The build leaves the catalog and inventory in place. Check the storage path printed by `doctor` before restarting. Use `./vman serve` with the usual access flags. The standard `./run.sh` explicitly selects the checkout's `machines/` directory, overriding the compiled default.

## Start the installed Linux build

Choose [Tailscale HTTPS](#tailscale-https-dashboard), [direct HTTPS](#direct-https-dashboard) or [SSH forwarding](#ssh-dashboard) for dashboard access. To use either alternative without host Tailscale, run the following on a fresh server.

```sh
sudo git clone https://github.com/oliverkofoed/vman.git /vman
sudo /vman/install.sh --no-start
```

Then follow the matching instructions below. The server needs KVM, a working TAP device, iproute2 and root privileges for the jailer and network namespaces. Guest enrollment uses the OAuth credentials of the VMAN account in every mode. The machine directory must be private, writable and on an executable filesystem. The checkout installer sets the default to `<checkout>/machines`. The examples below assume a checkout at `/vman` prepared with `sudo /vman/install.sh --no-start`. A standalone Go build defaults to `/data/machines`. Keep the executable, parent directories and data under trusted administration.

### Direct HTTPS dashboard

For a private server with a reachable IP address and an existing certificate, VMAN can serve HTTPS directly without any host Tailscale API or SSH forward. Use a DNS name that resolves to the selected interface. For a fresh install, run the following as root with your own host, address, certificate paths and owner login.

```sh
cd /vman
umask 077
mkdir -p logins
openssl rand -hex 32 > logins/admin@localhost.code
./vman serve --dir /vman/machines --owner admin@localhost \
  --https-host vman.example.com --https-ip 192.0.2.10 --port 9443 \
  --cert /vman/fullchain.pem --key /vman/key.pem \
  --login-dir /vman/logins
```

Sign in with the contents of the code file. Keep this reusable credential private. Each VMAN account needs its own 32-byte random code in a mode-0600 file named `<login>.code`. Replacing or removing a code invalidates its active dashboard sessions. The browser keeps a session token in tab storage for up to 12 hours. Sign out from the top bar. The VM API requires separate bearer tokens.

VMAN reads the configured certificate and key at TLS handshakes. The certificate provider must handle renewal.

### SSH dashboard

Use a root-owned socket directory protected against writes by other users. Map each Linux SSH user to their VMAN login.

To **keep Tailscale HTTPS and add SSH** on an existing installation, start the controller with both options. Replace the example mapping with your Linux user and existing VMAN login.

```sh
sudo /vman/run.sh --tailscale-https --port 8443 \
  --ssh-socket /vman/dashboard.sock --ssh-port 14321 \
  --ssh-accounts alice=alice@example.com
```

VMAN keeps HTTPS on the server’s Tailscale IP. SSH works while VMAN waits for Tailscale to become available. `--ssh-port` sets the expected browser port on your computer and defaults to 14321 when both are enabled. The server opens no extra TCP port. Agent Access shows the API address for the connection you’re using.

For **SSH only**, omit `--tailscale-https`. This works without Tailscale installed. In this mode `--port` sets the local forward port unless you specify `--ssh-port`.

```sh
cd /vman
sudo ./vman serve --dir /vman/machines --owner admin@localhost --ssh-accounts alice=admin@localhost \
  --ssh-socket /vman/dashboard.sock --port 14321
```

On your computer, make an outbound SSH connection and keep it open.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:14321:/vman/dashboard.sock alice@server
```

Open [the forwarded dashboard](http://127.0.0.1:14321). The server listens on a Unix socket. It obtains the connecting Linux UID from the kernel and looks up the configured VMAN account. Every process that can use this local forward has that account's dashboard privileges. Keep the port on loopback and use it on a trusted computer. Close the SSH connection to end local access. Guest uptime is independent of the forward.

For another user, create their VMAN account and include their separate Linux user and login in the comma-separated mapping on startup. They run their own forward. The bearer API still requires a token and is available through the same forward. Avoid giving an untrusted agent access to the owner's dashboard forward.

### Tailscale HTTPS dashboard

The installer defaults to this mode. It requires a running Tailscale daemon on the server.

```sh
cd /vman
sudo ./vman doctor
sudo ./vman serve --dir /vman/machines --owner 'you@example.com'
```

Set the first owner to the exact login shown by Tailscale for your personal device. On later starts use `sudo ./vman serve`. The owner is persisted. Specify `--dir /absolute/path` to choose another private directory. Use a distinct directory for each instance.

- Open the HTTPS address printed at startup. The default port is 8443. Enable HTTPS certificates on the host tailnet. VMAN binds to the host's Tailscale IPv4 address and asks tailscaled for a certificate for its DNS name. Use that DNS name, including for API calls.
- Sign in from a personal, untagged Tailscale device. VMAN looks up the connecting IP through the local Tailscale socket. Restrict access to the VMAN port with tailnet policy. Avoid placing a forwarding proxy in front of this listener.
- If KVM is unavailable, the management interface can still run. It shows the reason and disables VM creation. A container needs access to KVM and permission to create private networks and run the jailer. Installing VMAN alone cannot grant these capabilities.

## Restarts and host startup

The same binary runs two processes. `vman serve` runs the controller, dashboard, API and Cloudflare connectors. It starts `vman runtime` on demand or attaches to the existing runtime through the private `runtime.sock` in the machine directory. The runtime keeps Firecracker, private DNS and networking alive. A single runtime owns each machine directory.

- **Controller restart** — Stop `vman serve` with Ctrl+C or SIGTERM, then run the same command again. Running guests keep their memory, uptime, Tailscale and SSH sessions. Dashboard sessions and Cloudflare connections may need to reconnect. The runtime continues to enforce VM expiry while the controller is offline. Disk and tailnet cleanup resume when it returns.
- **Host restart** — On startup the controller boots previously running VMs from their disks with their existing identities. It leaves stopped and failed VMs off and cleans up expired VMs. In-memory work is lost. Configure services inside each guest to start on boot.
- **Automatic startup** — On a systemd host an administrator can enable **Settings → Server settings → Start VMAN on boot**. This installs `vman.service` and `vman-runtime.service` under `/etc/systemd/system`, enables the controller for the next boot and reloads systemd. The controller starts the runtime as a dependency. Turning the checkbox off removes the boot link and leaves both services running. The initial setting is off. VMAN captures the current executable path, working directory and dashboard options. Use permanent, root-controlled paths. If launch options change, turn the setting off and on from the new launch.
- **Upgrades** — With systemd managing VMAN, replace the binary atomically and run `sudo systemctl restart vman.service`. Restarting `vman-runtime.service` interrupts guests, so schedule runtime upgrades for maintenance. On manual installations, keep the runtime process alive across controller restarts. Stop guests before replacing a version that predates the separate runtime or rolling back to one.

The runtime and controller both require access to the same machine directory. To supervise them separately, launch `vman runtime --dir /vman/machines` first, then add `--external-runtime` to the usual `vman serve` command. In that mode guest recovery proceeds while the dashboard waits for its IP address or TLS certificate.

## Configure an account

Add your OpenSSH public key under **Settings → SSH keys**. The web terminal and same-account VM networking work without a guest tailnet.

### Connect a tailnet for guest SSH

Configure this before creating the account’s first VM. Changing tailnets currently requires removing the account’s VMs.

1. In the Tailscale admin console, select the tailnet your VMs should join. Copy the name ending in `.ts.net` from [DNS](https://console.tailscale.com/admin/dns).
2. Open [Access controls → Tags](https://console.tailscale.com/admin/acls/visual/tags). Choose **Create tag**, enter `vman` and save. Use the full tag `tag:vman` in VMAN. If you already have a dedicated VM tag, use it throughout instead. Allow your devices to reach the tag on TCP port 22 for SSH.
3. In [Trust credentials](https://console.tailscale.com/admin/settings/trust-credentials), choose **Credential → OAuth**. Enable **Write** for **Auth Keys** (`auth_keys`) and **Devices → Core** (`devices:core`). Select the same VM tag for both permissions.
4. Choose **Generate credential**. Copy the client ID and secret before closing the page. Tailscale only displays the secret once. See [Tailscale’s OAuth client guide](https://tailscale.com/docs/features/oauth-clients) for role requirements.
5. In VMAN, open **Settings → Private network → Connect** and enter all four values. The client determines the destination tailnet. The name is a display label.
6. Choose **Create VM**. VMAN caches the image on first launch and issues a single-use enrollment key. Open the VM page to check its Tailscale address and SSH host key.

### Add another person

In **Accounts → Add account**, enter the person’s exact login, set limits and select reserved or shared policies per resource. VMAN sends no email. Send them the dashboard URL. For SSH mode, configure the user mapping above. For Tailscale HTTPS mode, separately share the host machine through Tailscale. Each person configures their own SSH keys and tailnet.

### Shared administration

The first login configured at installation remains the **Server owner**. New accounts default to **Member**. To promote or demote an existing user, open **Accounts**, edit their account, change **Server role** and save. Changes apply on the next request, including in an open session.

Server admins can grant or revoke admin access, suspend other accounts, change quotas and server settings, manage shared images, and inspect, stop or delete VMs across accounts. They can view performance history for deleted VMs. The original owner cannot be demoted or suspended. Admins cannot demote or suspend themselves.

SSH keys, web terminals, private images, guest tailnet credentials and API tokens remain account-specific. A server admin's bearer tokens still operate only on that account's VMs.

## Server diagnostics

Admins can open **Settings → Server diagnostics** to see the running controller and VM runtime builds, uptime, runtime heartbeat, host kernel, storage and recent VM failures. The installer uses a Git release description or a short commit ID for the build. After a controller upgrade the runtime can still be on an older revision. Older runtimes may omit build details. Schedule downtime before restarting the runtime.

VMAN checks the runtime every five seconds and flags replies older than 15 seconds. The panel lists the last five failure and recovery events from the past day. It also shows storage used by VM disks, the catalog cache, imported images and snapshots. The five largest VM disks link to their machine pages. Shared blocks may count more than once.

### Disk pressure protection

Admins can change both thresholds under **Settings → Server settings → Configure**. VMAN subtracts the host reserve and pending disk operations from free space on the machine filesystem.

- Below **10 GiB**, everyone sees a warning. Smaller operations can still proceed.
- At **4 GiB** or less, or if VMAN cannot measure free space, it pauses new disk allocations. The dashboard and API also reject work that would leave less than this safety margin. Checks include new VMs, clones, disk growth, conversion to guaranteed storage, snapshots, uploads and image downloads. A missing catalog image needs space alongside the new VM disk.
- VMAN checks each request and resumes admission as space becomes available. The dashboard refreshes every five seconds. Use **Images → Remove from cache** to free cached catalog files or remove unwanted data manually.

Pressure alone never stops a VM or deletes data. You can start provisioned VMs, adjust CPU and RAM on stopped VMs, and stop or delete VMs. The margin limits VMAN allocations. Existing thin disks and other host programs can still consume free space. Keep enough space for the controller, database and running guests.

## Reading the overview

With **All accounts** selected, admins can switch between **Whole host** and **VMs only**. Whole host samples Linux every 10 seconds, even when there are no VMs. The bottom **Other** layer covers the rest of the system, including VMAN itself, other applications and cached images.

CPU, memory and storage start at zero and use the full host capacity as the top of each axis. Switching to **VMs only** or zooming keeps the same scale. Account views use the account’s quotas. Network and individual archived VM charts scale to the visible peak.

- **CPU** compares busy logical CPUs with Firecracker process CPU time.
- **Memory** compares total RAM minus Linux's available memory estimate with Firecracker resident memory.
- **Storage** covers the filesystem containing the VM directory. Each VM contributes allocated disk blocks even when stopped. Separate filesystems elsewhere on the host are excluded.
- **Network** shows guest traffic in both views. Adding counters from host, tunnel and virtual interfaces could count the same bytes more than once.

For each metric, the stack shows the VM breakdown at the host peak in that interval. Attribution is approximate. Shared pages or extents can overlap, so VM contributions are scaled proportionally if their sum exceeds host usage. Unattributed activity falls under **Other**. History before the first host sample, **VMs only**, and individual account views use guest-reported measurements.

## CPU modes

Choose a mode in **Create VM**. To change it later, stop the VM and select **Change CPU mode**. VMAN assigns CPUs on start and releases them on stop, deletion or expiry. A stopped VM keeps its mode and needs available capacity when started again.

| Mode | Scheduling | Host capacity cost |
| --- | --- | --- |
| Shared | Linux schedules guests together in the shared pool. | Only this pool uses the host overcommit factor. |
| Reserved | Linux schedules these VMs on a separate set of logical CPUs sized to their active vCPUs. | One logical CPU per vCPU, with no overcommit. |
| Dedicated | Each Firecracker vCPU thread is pinned to one complete core. Other VMAN guests are excluded from all sibling threads. | One core per vCPU, including every SMT sibling. |

VMAN selects complete cores available to its runtime, preferring one NUMA node. A two-vCPU dedicated VM on a two-thread-per-core host holds four logical CPUs. Its account uses two vCPUs. Guest details show the assigned Linux CPU IDs and total threads held. CPU affinity applies to this runtime's Firecracker processes. Host processes, interrupts and an outer hypervisor still use their own scheduling policies. Memory placement is independent.

In **Accounts**, the owner sets **Allowed CPU modes** for each member and their tokens. Shared accounts default to shared only. Accounts with reserved CPU quotas default to reserved and can also choose shared. The owner has all modes. An account reservation holds its quota even when idle. Dedicated siblings cost extra host capacity. Stop affected VMs before reducing permissions.

On upgrade from a version without CPU modes, stop the guests and update both the controller and runtime. Existing VMs inherit the account default. VMAN reuses valid pins across controller restarts and checks them against the host topology at cold boot. A guest that cannot be placed fails with a reason instead of running with reduced isolation.

## Networking

VMAN registers each guest with a unique hostname, verifies its Tailscale identity, then sets the machine name to the VM name. If that name is taken, VMAN tries a short numeric suffix such as `buildbox-1`. Existing guests get the same update when running. VMAN preserves manually assigned machine names. With MagicDNS enabled, use the new name for SSH. The old DNS name stops resolving when the device is renamed. Stopping a VM keeps its registration. Deleting it or letting it expire queues removal by device ID.

Guests in one account reach each other at `<name>.vman` or the returned `privateIp`, even without Tailscale. Bind guest services to a reachable interface. For example, from a sibling VM run `curl http://web-01.vman:8080/`. Private IPs are scoped to one account and may repeat in other accounts. TCP and UDP are supported. Port 9988 is reserved for the guest service. Agent-created VMs share this same network with their account's other VMs.

Each guest has a separate TAP in an anonymous namespace. A userspace IPv4 stack forwards TCP and UDP to public addresses and same-account peers. It filters private, link-local, metadata and local destinations. VMAN does not change system routing, install firewall rules or enable IP forwarding. The peer address is a virtual destination. Traffic is proxied, so applications should authenticate callers independently of source address. The guest uses userspace Tailscale.

### Publish a web service

1. Under **Networking → Connect domain**, enter your Cloudflare zone and a token with Zone Read, DNS Edit on that zone and Cloudflare Tunnel Edit on its account.
2. Choose **Publish route**. Select a hostname with no conflicting DNS record, a path and one or more VM targets. VMAN creates a locally managed tunnel for the zone and proxied DNS records for published names.
3. Configure HTTPS enforcement at the Cloudflare edge. Public endpoints need their own application authentication.

Each connector runs with a separate UID and receives access to its zone's Unix socket and credentials. The proxy checks the account and hostname, selects the longest path segment prefix and rotates among reachable TCP targets. All targets unavailable returns HTTP 503. Health checks establish TCP connections. They do not test application semantics.

## API and agents

For a coding agent, open **Agent access**, select a token and click **Copy instructions**. Paste the instructions into a trusted agent session along with the task. For example, ask it to create a two-hour Debian VM, connect over SSH and install your project.

- The agent needs access to the API. For remote SSH, [connect the account’s tailnet](#connect-a-tailnet-for-guest-ssh) before creation and allow the agent to reach the guest on TCP 22. An agent running in another VM in the same account can use `privateIp`.
- The agent generates a fresh local Ed25519 key pair per VM and sends only the public key in `sshPublicKey`. No saved account key is required. Existing account keys still apply by default. Keep the generated private key directory for reconnections.
- The agent polls the VM until the guest and SSH key are ready. It pins the full `hostKey` returned by the API in a per-VM `known_hosts` file before connecting as root. If the key changes unexpectedly, stop and investigate.
- A first visit creates a token. Each agent token lasts one year and manages only VMs it creates. Create additional tokens to customize count, lifetime, size and permissions. Agents use catalog images. Revocation or expiry withdraws managed SSH grants on v2 guests.

Ordinary **API tokens** manage all VMs in one account until revoked. This example assumes a saved account key.

```sh
export VMAN_URL=https://your-host.your-tailnet.ts.net:8443
# Set VMAN_TOKEN privately in your shell.
curl -fsS "$VMAN_URL/v1/vms" \
  -H "Authorization: Bearer $VMAN_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: build-001" \
  -d '{"name":"build","image":"debian-stable","vcpus":2,"ramGiB":4,"diskGiB":30,"ttl":"2h"}'
```

| Request | Action |
| --- | --- |
| GET /v1/vms | List visible VMs |
| POST /v1/vms | Allocate a VM and queue boot |
| GET /v1/vms/{id} | Read current state |
| POST /v1/vms/{id}/start | Start from the existing disk |
| POST /v1/vms/{id}/stop | Shut down and retain the disk |
| POST /v1/vms/{id}/reboot | Restart |
| POST /v1/vms/{id}/cpu-mode | Set `{"cpuMode":"dedicated"}` on a stopped VM. Agents need power permission. |
| POST /v1/vms/{id}/resize | Change a stopped VM, for example `{"vcpus":4,"ramGiB":8,"diskGiB":40}`. Omitted sizes stay unchanged. |
| POST /v1/vms/{id}/clone | Copy a stopped VM in this account. Supply a fresh `name` and optional create settings. |
| POST /v1/vms/{id}/restart-policy | Set `{"restartPolicy":"on-failure"}` or `{"restartPolicy":"manual"}`. Agents need power permission. |
| DELETE /v1/vms/{id} | Queue deletion of disk and route memberships |

Create requests accept `cpuMode` with `shared`, `reserved` or `dedicated`. Omit it to use the account default. A dedicated VM reports `pinnedCpus` as a comma-separated list in vCPU order and `cpuSlots` as the number of logical CPUs held while active.

Send a unique `Idempotency-Key` on create, clone and resize. Reuse it for retries of the same request. Agents need separate clone and resize permissions. Their VM count, scope, lifetime and size limits still apply. Expiry runs independently of API traffic. Provider cleanup is retried in the background.

## Guest operations

### Migrating legacy guests to v2

Upgrade both controller and runtime in a maintenance window with all VMs stopped. Back up the private directory first. The first launch migrates the inventory and metric samples. Install a fresh catalog and use **Images → Update** for previously cached images. Replace old guests by creating a fresh v2 VM, copying application data over SSH, testing it and switching routes before retiring the old VM. Updating an image does not modify existing disks. Custom images need the matching guest service and image configuration.

### Managing v2 guests

- **Recovery** defaults to `manual`. With `on-failure`, a confirmed unexpected Firecracker exit holds the compute reservation for retries after 5, 15, 30, 60 and 120 seconds. Ten healthy minutes reset the counter. Stop or delete cancels recovery. A missed heartbeat alone never starts a replacement.
- **Terminal** opens a root shell in a running v2 guest over the private runtime channel. Only the VM account's dashboard login can open it. Four sessions per account, single-use 20-second tickets, traffic limits and a 15-minute idle timeout apply. Activity records session access. Terminal contents are excluded. Check **Boot log** if the guest service is down.
- **SSH access** defaults to all current account keys. Pass `keyNames` to select a subset. Removing an account key or expiring or revoking a token withdraws its grants. A key with another valid grant remains. `keyStatus` shows `pending` until the guest acknowledges the change, `applied` on success and `unsupported` on legacy guests. Offline guests reconcile at startup. VMAN ends identifiable managed SSH sessions. Root can copy credentials or bypass guest controls. Review independently installed keys, forwarded connections and external permissions separately.
- **Suspend** in Accounts invalidates dashboard access, revokes API and agent tokens, and withdraws managed SSH access. Running workloads and public routes remain. Resuming restores account grants, and users must issue new tokens. Use **Remove tailnet device** on a stopped v2 VM to queue Tailscale removal and disable automatic enrollment for that VM.
- **Cloud-init** takes `userData` up to 32 KiB starting with `#cloud-config` or a shebang. VMAN stores pending input encrypted and supplies it on a separate read-only `CIDATA` ISO. The guest reads the ISO in userspace and feeds the NoCloud seed directory. Treat input and logs inside the guest as visible to root. Poll `initialization` separately from `phase`. A running VM may still be initializing. Failed or interrupted scripts are never replayed automatically. Inspect `/var/log/cloud-init-output.log` and `/var/log/cloud-init.log` in the guest.
- **Resize** requires a stopped VM. CPU and RAM can go up or down. Disk can only grow. VMAN stages and syncs a replacement before the atomic rename. The old disk remains in place until the copy succeeds. Check `filesystem` on the next boot. Compute placement is checked when starting.
- **Clone** requires a stopped v2 source. The new VM gets its own ID, network addresses, machine identity, SSH host keys, Tailscale registration and first-boot state. Select keys again. Public routes and agent grants stay with the source. Assume application credentials and data on the copied filesystem are shared with the new guest.
- **History** in Overview and Account performance includes deleted and expired VMs within the selected range. Select an archived VM for a read-only timeline. Absolute usage preserves measurements across resizing. Earlier samples use the last known size during migration. Already purged history cannot be restored.

## Storage and images

New disks default to `diskPolicy: "guaranteed"` on supported ext4 and XFS storage. A failed preallocation fails the operation. Allow enough space for a full staged copy on growth or conversion. The guarantee covers private filesystem blocks on fully backed storage. Underlying thin volumes, device capacity, host snapshots and hardware failures remain the operator's responsibility. The host reserve limits admission. An unused account quota cannot prevent other host applications from consuming free space.

Existing disks default to `thin`. Choose **Resize → Guaranteed** while stopped to convert one. Thin storage allocates on write, so writes can fail when storage fills. Both policies charge the logical disk size. Thin copies try a reflink where the filesystem supports it and fall back to a sparse copy. Copying a guaranteed source keeps its extents private. Reported host block counts can include shared extents.

The machine directory holds `vman.db`, `master.key`, `catalog/`, `images/`, `disks/`, `jails/`, `bin/`, `tunnels/`, `tmp/` and bounded VM console logs. Keep the whole directory private. Back up the database, master key, images and disks together with VMAN stopped. Credentials and inventory are encrypted with the local master key. Guest disks, telemetry, temporary connector credentials and console logs require filesystem protection. History uses peak values in 15-second, 6-minute, 42-minute and 3-hour buckets with up to 30 days of retention. Guest-reported data is for monitoring. Capacity checks use allocated sizes.

The local manifest at `catalog/images.json` lists image ID, OS, name, version, byte size, uncompressed SHA-256 and a catalog filename or public HTTPS URL. New catalog entries load at startup. Update existing cached images from the dashboard after replacing the manifest. Existing VMs keep their own disks. Custom imports accept raw ext4 or gzip and require the uncompressed digest and VMAN guest service. Uploads are limited to 8 GiB and expanded imports to 32 GiB. VM snapshots are private and require a stopped VM. Snapshots can contain application credentials. The guest refreshes SSH and Tailscale identity on a new VM ID.

## Manual build

For preview, tests and the source layout, see [Contributing](../CONTRIBUTING.md). For a manual build, use Go 1.24.1 or later and Node 22.19 or later. On a Linux amd64 builder with curl and GNU tar, run

```sh
npm ci --ignore-scripts
npm run build
npm test
bash scripts/bundle.sh
CGO_ENABLED=0 go build -trimpath -o vman .
```

The bundle script verifies pinned SHA-256 values before extracting helpers. This manual build uses the standalone storage default. For checkout-local tools and an explicit storage default, use `./build.sh`.

For a fresh catalog, run `scripts/catalog.sh /absolute/path/to/catalog` as root on a trusted disposable Debian amd64 builder after bundling. It uses debootstrap, Debian archive keys, a pinned Ubuntu keyring, e2fsprogs, Python 3.11+, Go and mount namespaces. Copy that catalog directory to the VMAN machine directory. Review and refresh pinned releases and rebuild images for security updates.
