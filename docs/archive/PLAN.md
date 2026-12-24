# VMAN delivery plan (archived)

This plan records eight features delivered in the single-host Go executable and embedded React dashboard. See [Guest operations](../operations.md#guest-operations) for rollout instructions, supported filesystems and guest requirements. Release checks describe test scenarios, including storage configurations that require dedicated test hardware.

| Order | What users get | Why this order |
| --- | --- | --- |
| 1 | History for deleted VMs and automatic crash recovery | Preserve evidence before changing sizes or restarting failed guests. |
| 2 | Storage guarantees and VM resizing | Create, resize and clone need the same disk accounting. |
| 3 | Access revocation and web terminals | Define who can retain a shell before adding a new way to open one. |
| 4 | Cloud-init and one-click cloning | A clone needs fresh identity, access policy and first-boot state. |

## 1. History and recovery

### Keep performance history after deletion

- Archive VM ID, account ID, display name, lifetime, deletion reason and allocation changes. Preserve samples on delete and expiry. Purge them by sample age under the existing **30-day** retention policy. Remove archive metadata when its history ages out. Exclude credentials, user data and disks.
- Record absolute CPU, memory and disk usage at collection time, before peak aggregation. Earlier versions of [the charts](../../dashboard/src/charts/metrics.js) multiplied historical percentages by current VM size. Convert surviving legacy samples using the last known size before enabling resizing. Already purged samples cannot be recovered.
- Make the overview and account charts include deleted VMs for the interval they existed. End all four series at deletion, including carried-forward disk usage. Show a read-only history page with a Deleted or Expired badge. Keep archives out of active counts, quotas, live VM APIs and action menus.
- Query history by account, VM ID and time range. Avoid adding every archived sample to every dashboard poll. Keep same-name VMs distinct and preserve account isolation.

**Release check** — Run a two-vCPU VM at 50%, resize to four, then delete it. Its earlier usage stays at one vCPU. Reuse its name in two accounts, restart VMAN and verify ownership, expiry and retention.

### Recover from unexpected exits

- Add a restart policy to Create VM, VM settings and the API. Default existing VMs to **Manual**. Offer **On failure** for long-running services. Keep the existing host reboot behavior for VMs that were running.
- Persist requested power state, exit reason, restart attempts and next retry time. Have the runtime retain unacknowledged exits across controller restarts. Reattach to a live guest before considering a replacement. Distinguish an intentional stop from a lost connection or a confirmed exit.
- Retry after 5, 15, 30, 60 and 120 seconds. Reset after ten healthy minutes. Keep the guest's compute allocation during backoff, release it on final failure, and show the reason and a manual retry button. Never restart on a missed heartbeat alone.
- Stop, delete, expiry and maintenance cancel retries. Missing disks, invalid configurations and failed initialization need attention. Do not retry destructive operations or start a second writer on the same disk.

**Release check** — Crash a guest during a controller outage, restart the controller twice, and verify one replacement. Stop or expire a guest during backoff and verify no replacement. Force a crash loop and verify the retry limit survives restarts.

## 2. Storage and sizing

### Make storage guarantees explicit

Keep account quota, promised space and actual disk use separate in Accounts and on VM details. All disk operations share one durable reservation record per request. Include staging files, cached images, snapshots, pending growth and host headroom in admission checks. Recheck filesystem free space before committing.

| Disk policy | Behavior |
| --- | --- |
| Guaranteed | Allocate the full writable extent before confirming success. Reject the operation if the filesystem cannot provide the guarantee. |
| Thin | Allocate on demand, prefer copy-on-write where supported and show the risk of running out of space. Charge the full logical size against quota. |

Default new disks to **Guaranteed** where supported. Classify existing sparse disks as thin until verified or converted while stopped. Offer a space estimate before conversion. For a guaranteed disk, use [preallocation](https://man7.org/linux/man-pages/man2/fallocate.2.html) on supported storage and ensure extents are private. Never silently downgrade.

An account's **unused** reservation is a separate promise. Guarantee future allocations only from an exclusively managed, fully backed pool with space held for idle quotas. On shared filesystems, label idle quotas as VMAN admission limits. Other host applications can still use free space. Do not repartition or change host mounts automatically.

**Release check** — Race two requests for the last available space on a disposable volume. Interrupt a copy and recover its reservation. Fill the remaining volume from outside VMAN, then write across an existing guaranteed guest disk. Verify no double counting or silent fallback.

### Resize stopped VMs

- Add **Resize** and `POST /v1/vms/{id}/resize` for vCPUs, CPU mode, RAM and disk GiB. Show old and new sizes, quota impact and the required stop. Let users increase or reduce CPU and RAM. Allow disk growth only.
- Serialize resize against start, snapshot, clone and delete. Validate permissions, account limits and CPU topology. Recheck compute availability on start because a stopped VM releases its CPUs and RAM.
- Record intent before growing the disk. Commit the new size after verifying the backing file. On interruption, reconcile actual length and resume safely. Never truncate a grown disk to roll back. Verify the existing guest `resize2fs` step on next boot and report filesystem growth separately.

**Release check** — Resize a stopped dedicated VM, interrupt at each disk commit boundary, then boot it. Check file contents, guest-visible capacity, CPU pins, stable SSH and Tailscale identity, and historical chart values.

## 3. Guest access

Introduce a versioned guest capability report. Ship updated Debian and Ubuntu catalog images. Show unsupported features and an explicit guest upgrade path for old or custom images. Replacing a catalog image alone does not update existing disks.

### Revoke access

- Track each managed SSH key by fingerprint, account, VM and issuing agent token. Separate VMAN-managed keys from guest-maintained keys. Reconcile desired keys on change and before SSH starts at boot. Preserve a key while another valid grant authorizes it.
- Revoke dashboard sessions and API permissions immediately. On agent expiry or revocation, withdraw its managed SSH grants and close its managed sessions. Support account suspension across dashboard, tokens and managed access. Treat tailnet device removal as a separate explicit action.
- Show **Applied**, **Pending** or **Unsupported** per guest. Require an acknowledgement before claiming guest-side removal. Track and terminate attributable managed sessions. Explain that independently installed keys, credentials copied by root and external tailnet permissions require separate action.

**Release check** — Revoke a key shared by two grants, revoke the last grant while the guest is offline, then boot it. Verify the old access fails, other users retain access and unsupported guests are clearly identified.

### Open a web terminal

- Add **Terminal** to VM details with a browser terminal, resize, copy/paste and explicit disconnect. Route a guest pseudoterminal through the runtime's private guest-service channel. It should work with SSH and Tailscale stopped. If the guest service itself is down, show bounded boot logs and a diagnosis.
- Require the owning account's signed-in dashboard session. Host administration alone grants no guest shell. Exclude agent and API tokens by default. Use a short-lived, single-use ticket bound to user, session and VM. Follow [WebSocket origin and session checks](https://cheatsheetseries.owasp.org/cheatsheets/WebSocket_Security_Cheat_Sheet.html). Never expose a host shell or put credentials in URLs.
- Limit concurrent sessions, traffic and idle time. Close the guest process on logout, revocation, VM stop or disconnect. Audit access times and identities without recording terminal input or output. A controller restart may disconnect the terminal while the VM continues running.

**Release check** — Use the terminal without SSH or Tailscale, reject cross-account access and ticket replay, then revoke access mid-session. Verify the guest shell exits.

## 4. Provisioning and cloning

### Cloud-init

- Add optional `userData` to creation and an **Advanced → Cloud-init** editor for cloud-config or shell scripts. Use real [NoCloud](https://docs.cloud-init.io/en/latest/reference/datasources/nocloud.html) with a read-only `CIDATA` drive, a per-VM instance ID and explicit metadata. Keep VMAN's private seed separate. Verify the bundled kernel can read the chosen drive format.
- Define boot ordering so VMAN owns networking, managed SSH access and Tailscale enrollment. Run first-boot provisioning once per instance. Report **Running** separately from **Initializing**, **Ready** and **Initialization failed**. Expose status to agents.
- Restrict size, encrypt stored input, omit it from ordinary API responses and logs, and warn that guest root can read it. Never replay a failed script automatically. Show owner-only diagnostics.

**Release check** — Install a package and create a marker on Debian and Ubuntu. Reboot without repeating the script. Test invalid data and a failing script, preserving terminal access for diagnosis.

### Clone a stopped VM

- Add **Clone** and `POST /v1/vms/{id}/clone`. Start with same-account, stopped sources. Let the user choose name, size, CPU mode, disk policy, keys, lifetime and fresh cloud-init input. Show estimated storage cost and copy method before confirmation.
- Reuse [VMAN's disk copy helper](../../internal/storage/space_linux.go). Probe [reflink support](https://man7.org/linux/man-pages/man2/ioctl_ficlone.2.html) on the actual source and destination filesystem. Prefer reflinks for thin clones, otherwise use an independent copy. Use private preallocated storage for guaranteed clones. Never hard-link writable VM disks.
- Give the clone a fresh VM ID, private address, machine ID, SSH host keys, Tailscale identity and cloud-init state before enabling network services. Do not inherit agent grants, public routes or source provisioning instructions. Require a compatible identity-reset path and warn that application data and manually installed credentials remain on disk.

**Release check** — Clone on ext4 and a reflink-capable test volume. Write different data to both VMs, delete the source, then boot the clone. Verify independent identities, access, routing, disk accounting and history.

## Rollout

Use the existing API authorization, CPU allocator, runtime and SQLite store. Make create, resize and clone idempotent and recover interrupted operations before accepting conflicting work. Apply account permissions and agent size limits on every path. Require explicit permission for cloning and resizing with an agent token.

Run migrations against a copy of an existing inventory. Test with two accounts, both catalog images and disposable KVM storage under `/data`. Verify recovery after controller and runtime restarts. Preserve the single executable and leave host startup settings unchanged. Document which changes require a runtime maintenance window or an updated guest image.
