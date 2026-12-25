# VMAN

VMAN lets people share a Linux/KVM server, launch Firecracker VMs from a browser or API, and reach them on separate tailnets.

## Server and accounts

VMAN ships as one Go executable for Linux x86-64 with KVM. By default the dashboard and API use the host’s Tailscale HTTPS address. The owner can [share the machine](https://tailscale.com/docs/features/sharing) and limit access to the dashboard port. Direct HTTPS and an SSH-forwarded Unix socket also work without Tailscale on the host. The SSH socket can run alongside Tailscale HTTPS. Each listener authenticates requests independently.

Admins grant access immediately with **Accounts → Add account**. VMAN sends no email. Members manage their own VMs. Server admins also manage accounts, quotas, shared images and host settings. Guest terminals and credentials stay private to each account.

Users add SSH public keys and can connect their own tailnet once with a [scoped OAuth client](https://tailscale.com/docs/features/oauth-clients). New VMs join that account’s tailnet with single-use keys. Provider credentials stay on the host.

The first visit to **Agent access** creates a token. Users can list, select, create and revoke tokens. Agent tokens last one year and control only the VMs they create, subject to configurable limits and permissions. Ordinary API tokens cover one account until revoked.

The copied instructions tell the agent to generate a fresh Ed25519 key pair locally for each VM and send only its public key as `sshPublicKey` on creation. No saved account key is required. The agent waits for the VM, pins the returned `hostKey` and connects as root over Tailscale on port 22. Expiry or revocation withdraws the token’s managed SSH grants on v2 guests. Offline guests reconcile at startup. Other valid grants and independently installed keys remain.

## Capacity

After setting aside host resources, the owner assigns each account limits for vCPUs, RAM and disk. Choose a policy per resource.

- **Reserved** holds the account’s quota in VMAN. Exclude it from the shared pool even when idle.
- **Shared** allows use up to the account limit while pool capacity lasts. Limits may exceed the pool in aggregate. The owner can also overcommit shared CPU. Keep RAM and disk within physical capacity.

On a 64-core server, setting aside 4 cores for the host and reserving 8 leaves 52 shared. At 2× overcommit, the pool admits 104 active vCPUs.

Choose shared, reserved or dedicated CPU scheduling within the account’s allowed modes. Dedicated mode pins each vCPU to a complete physical core and excludes other VMAN guests from its sibling threads.

Both thin and guaranteed disks count at their logical size. Guaranteed storage preallocates private blocks on supported filesystems. Thin disks allocate on write and can run out of space.

After host and pending reservations, VMAN warns below 10 GiB and pauses new allocations at 4 GiB or less, or when free space is unknown. Requests must leave the safety margin intact. Admins can adjust both thresholds and inspect storage under **Settings**. Disk pressure alone never stops VMs or deletes data.

## Dashboard

Stack four charts vertically on the overview for CPU, memory, storage and network traffic. Align their time axes and stack one area per VM, using the same color for that VM throughout. Show disk I/O on the VM detail page. Show actual usage alongside allocation and limits. On the server view, distinguish physical CPU capacity from allocated vCPUs.

- In **Whole host**, stack **Other** below the VMs for CPU, memory and storage on the VM filesystem. Keep network traffic and account views scoped to VMs.
- Scale CPU, memory and storage from zero to host capacity or the selected account’s quota. Keep these limits when zooming. Scale network traffic and individual archived VM charts to visible usage.
- Switch between 1 hour, 24 hours, 7 days and 30 days. Hover to read all charts at the same instant. Drag to zoom. Mark starts, stops and reboots on the timeline.
- Give each VM a sparkline in the list. Click through for detailed charts, its SSH command and public routes.
- Users see their account and VMs. Admins can also view the whole server and break usage down by account. Keep 30 days of history locally, preserving peaks when summarizing older samples.

## VM lifecycle

The dashboard sends actions to `/v1/action`. Scripts use the bearer API under `/v1/vms`. Both enforce the same account limits. For example, `POST /v1/vms` creates a Debian VM and queues it to boot.

```json
{"name":"build","image":"debian-stable","vcpus":2,"ramGiB":4,"diskGiB":30,"ttl":"2h"}
```

- **Create.** Check capacity atomically on create and start. Return the VM ID or explain the shortfall. Retry the same request with its idempotency key. Supply optional cloud-init `userData` for first boot.
- **Images.** Verify and cache Debian stable and Ubuntu LTS per host. Allow image imports and snapshots of stopped VMs. Give each VM a private writable disk and unique SSH host keys.
- **Inspect.** Show boot status, tailnet enrollment, errors and an SSH command. The owning account can open a web terminal on a running v2 guest.
- **Stop or restart.** Stopping releases CPU and RAM and retains disk and identity. Shared capacity may be unavailable on restart. Optional on-failure recovery retries unexpected exits with increasing delays.
- **Resize or clone.** Stop the VM before changing CPU, memory or disk size. Disks can only grow. Clones of v2 guests get fresh identities. Thin clones use copy-on-write where supported.
- **Delete or expire.** Remove the VM, disk and route memberships and queue tailnet removal. Retain performance history for 30 days from sampling. Omit `ttl` for no automatic expiry.

## Networking

Use the [Firecracker jailer](https://github.com/firecracker-microvm/firecracker/blob/main/docs/prod-host-setup.md), resource limits and an isolated network namespace per VM. Allow public IPv4 TCP and UDP. Block direct guest access to the host, LAN, metadata services and other accounts. VMs within one account reach each other through private IPs and names such as `web1.vman`. Tailnet policy controls access from other devices.

VMs are private by default. Each account can connect its own Cloudflare domains and publish HTTPS routes through [Cloudflare Tunnel](https://developers.cloudflare.com/tunnel/get-started/). Restrict each connector to its account's proxy listener. VMAN matches hostname and longest path prefix, then balances requests round-robin across healthy targets belonging to that account.

| Public route | VM targets |
| --- | --- |
| `app.example.com/` | `web1:8080`, `web2:8080` |
| `app.example.com/api` | `api:3000` |

Skip stopped or unhealthy targets. Return 503 if none are available. Unpublish removes the route without stopping VMs.

## Acceptance test

Two users launch VMs from one cached image and SSH over separate tailnets. Fill the shared pool and verify a reserved VM still starts. A CPU spike appears in the VM, account and server charts. Stop `web1` and verify `web2` serves all web traffic while `/api` still reaches `api`.

## Later

Run the same binary on additional servers. Manage them from one dashboard while respecting each server's owner and allocations. Disks stay local.

## Implementation

VMAN embeds the dashboard, JSON API and SQLite store. It handles metrics, routing and load balancing in Go.

At startup VMAN extracts the bundled Firecracker, jailer, guest kernel and `cloudflared` into private storage. Isolate each Cloudflare connector by account.

A separate runtime keeps VMs and private networking running through controller restarts. After a host reboot, VMAN processes expirations and boots previously running VMs from disk. Stopped VMs stay off. Admins can enable systemd startup in Settings.
