# VMAN dashboard preview

A React UI and in-memory Go mock share one loopback address. The preview starts as Oliver, the server owner. Switch to Alex from the profile menu to see the member experience. Use **Settings → Reset demo** for a fresh scenario.

## Run

Use Go 1.24+ and Node.js 22.19+.

```sh
npm ci
npm start
```

Open [the dashboard](http://127.0.0.1:4321/). Set `VMAN_PORT` to change the preview port. For live frontend edits, run `npm run dev` in another terminal. Vite proxies `/v1` to port 4321.

To ship the local preview as one binary, run `npm run build && go build -o vman .`. The Go server embeds `static/dist`, including fonts and icons. Rebuild after UI changes. Run `npm test` for Go policy checks and React integration tests against a temporary mock on an ephemeral port.

## Try it

- The overview shows all accounts for an owner. Choose an account to filter the charts. CPU, memory, storage and network share a timeline. Each color tracks one VM. Hover an area to read the VM’s usage across all four charts, click a legend entry to pin it, and drag across any chart to zoom all four. Network combines inbound and outbound traffic.
- Create a VM and try stop, start, reboot and deletion. An optional lifetime triggers cleanup on the next server request after expiry. Two accounts share the server with reserved and shared allocations.
- Use **Images → Add image** for the catalog, an import or a VM template. Imports simulate adding metadata. File contents stay on the client.
- In **Networking**, add an HTTP route with two VM targets, then stop one VM and check route health. The preview treats running targets as healthy.
- Open **Agent access** to get one default token on the first visit per account. Create additional named tokens, select an active one to copy instructions, or revoke access. Tokens last one calendar year unless revoked or the preview resets. Each can manage up to two of its own VMs with up to 2 vCPUs, 4 GiB RAM, 30 GiB disk and a two-hour lifetime, subject to account limits.

## SSH from an agent

The bearer token authorizes VMAN API calls. For shell access, the agent supplies one OpenSSH public key in `sshPublicKey` on `POST /v1/vms`. Its private key stays on the agent machine. The mock validates the key and records only its fingerprint in `sshKeyFingerprint`. There is no SSH service on the sample addresses.

On a live host, VMAN would install that key in the guest’s root authorized keys at first boot. The agent must be able to reach TCP port 22 on the guest’s tailnet. Once the VM joins, read `ip` from `GET /v1/vms/{id}`, verify the host key with the operator and use `ssh -o IdentitiesOnly=yes -i ~/.ssh/vman_agent root@<ip>`. Revoking a VMAN token stops API access. Remove the key inside the guest or delete the VM to end SSH access.

## Mock boundary

This preview uses generated metrics, mock identities and in-memory state. The default in-memory preview clears changes and tokens on restart. The Linux build below persists inventory only. It sends no invitations, boots no guests and makes no provider calls. No real credentials are needed.

For redisplay, the mock keeps agent secrets in process memory and returns the selected secret only through the preview action. Token lists contain metadata only. The bearer API enforces account and agent scope for simulated machines. The local dashboard endpoints deliberately allow persona switching and reset without sign-in. Anyone with local access can use them. Keep this demo on loopback and use trusted clients only. Production requires authenticated sessions, server-side filtering and authorization for every dashboard endpoint, durable state and real infrastructure providers.

| Request | Behavior |
| --- | --- |
| `GET /v1/vms` | List machines visible to this token |
| `POST /v1/vms` | Create from JSON with optional `Idempotency-Key` |
| `GET /v1/vms/{id}` | Inspect a machine |
| `POST /v1/vms/{id}/{start,stop,reboot}` | Change power state when permitted |
| `DELETE /v1/vms/{id}` | Delete when permitted |

All five endpoints expect `Authorization: Bearer <token>`. An agent can use catalog images and access only VMs created with that same grant. Revocation or token expiry leaves its existing VMs subject to their own deadlines. A standard API token manages its account's VMs.

The UI currently uses `GET /v1/state` and `POST /v1/action` with a preview-only header. Both API surfaces share the same VM operations and capacity checks.

## Linux preview under /data

From the provisioned container, run `cd /data/vman && ./vman` in the foreground. The dashboard listens on 127.0.0.1 port 4321. A local SSH forward can reach it without exposing the unauthenticated preview to other machines.

The Linux build from `./build-data.sh` uses the toolchain and caches in `/data/vman/.build` and the installed Go compiler. It embeds the dashboard and sets the machine directory to `/data/machines`. That directory must already exist and be writable. The preview saves its mock inventory to `vman-preview.json` there and locks the directory to prevent concurrent writers. Credentials and tokens still reset on process restart. The preview does not create guest disks or boot Firecracker. Ordinary local builds use memory unless `VMAN_MACHINES_DIR` is set.
