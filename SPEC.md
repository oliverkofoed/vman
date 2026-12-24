# VMAN

VMAN lets people share a Linux/KVM server, launch Firecracker VMs from a browser or API, and reach them on separate tailnets.

## Server and accounts

Build VMAN in Go and distribute it as a single `vman` executable for Linux with KVM.

Each server has one trusted owner. The owner joins the server to their tailnet, [shares the machine](https://tailscale.com/docs/features/sharing) with individual users and restricts their access to VMAN's HTTPS port. The dashboard and API listen only on Tailscale. VMAN maps Tailscale identities to accounts and issues revocable account tokens for scripts.

Admins use **Accounts → Add account** to grant access immediately. VMAN sends no email. Members manage only their own resources. Each account adds an SSH public key and connects its own tailnet once with a [scoped OAuth client](https://tailscale.com/docs/features/oauth-clients). New VMs automatically join that tailnet using single-use enrollment keys. Provider credentials stay on the host.

The first visit to Agent access creates one token per account. Users can list, select, create and revoke agent tokens. Each lasts one year and controls only VMs it creates.

For SSH, pass the agent’s public key as `sshPublicKey` on VM creation. Install it only in that guest. The agent keeps its private key and connects as root to the returned `ip` over the tailnet on TCP port 22. Revoking API access leaves SSH keys in place.

## Capacity

After setting aside host resources, the owner assigns each account limits for vCPUs, RAM and disk. Choose a policy per resource.

- **Reserved** guarantees the allocation. Exclude it from the shared pool even when idle.
- **Shared** allows use up to the account limit while pool capacity lasts. Limits may exceed the pool in aggregate. The owner can also overcommit shared CPU. Keep RAM and disk within physical capacity.

On a 64-core server, setting aside 4 cores for the host and reserving 8 leaves 52 shared. At 2× overcommit, the pool admits 104 active vCPUs.

## Dashboard

Stack four charts vertically on the overview for CPU, memory, storage and network traffic. Align their time axes and stack one area per VM, using the same color for that VM throughout. Show disk I/O on the VM detail page. Show actual usage alongside allocation and limits. On the server view, distinguish physical CPU capacity from allocated vCPUs.

- In **Whole host**, stack **Other** below the VMs for CPU, memory and storage on the VM filesystem. Keep network traffic and account views scoped to VMs.
- Switch between 1 hour, 24 hours, 7 days and 30 days. Hover to read all charts at the same instant. Drag to zoom. Mark starts, stops and reboots on the timeline.
- Give each VM a sparkline in the list. Click through for detailed charts, its SSH command and public routes.
- Users see their account and VMs. Admins can also view the whole server and break usage down by account. Keep 30 days of history locally, preserving peaks when summarizing older samples.

## VM lifecycle

The dashboard uses the same API as scripts. For example, `POST /v1/vms` creates and starts a VM.

```json
{"name":"build","image":"debian-stable","vcpus":2,"ramGiB":4,"diskGiB":30,"ttl":"2h"}
```

- Check capacity atomically on create and start. Return the VM ID or explain the shortfall. Retrying with the same idempotency key returns the original ID.
- Verify and cache Debian stable and Ubuntu LTS once per version per host. Give each VM a private writable disk and unique SSH host keys.
- List or inspect VMs for boot status, tailnet enrollment, errors and an SSH command.
- Stop releases CPU and RAM. Disk and identity survive stop, start and reboot. Shared capacity may be unavailable on restart.
- Delete or expiry removes the VM, disk, tailnet device and route memberships. Omit `ttl` to keep indefinitely. After host reboot, process expirations before restarting previously running VMs.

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

Bundle versioned copies of Firecracker, its jailer and `cloudflared`. Extract each helper on first use and supervise it as a separate process. Isolate each Cloudflare connector by account.
