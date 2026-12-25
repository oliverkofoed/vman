import { cpuModes } from "./components/ui";

export function instructions(g, token, actor, data) {
  const preview = !data.actor;
  const images = data.images
    .filter((m) => m.source === "Catalog")
    .map((m) => m.id);
  const modes = cpuModes(actor);
  const example = {
    name: "build-01",
    image: images[0] || "<catalog-image-id>",
    vcpus: g.vcpus,
    cpuMode:
      actor.reserved[0] && modes.includes("reserved") ? "reserved" : "shared",
    ramGiB: g.ramGiB,
    diskGiB: g.diskGiB,
    ttl: g.lifetime + "h",
    sshPublicKey: "<contents of id_ed25519.pub>",
  };
  return [
    ...(preview
      ? [
          "VMAN preview · Simulated VMs only. Do not connect to its example IPs.",
          "API base URL: " +
            location.origin.replace("://localhost:", "://127.0.0.1:") +
            " (loopback only)",
        ]
      : data.address
        ? [
            "VMAN API · HTTPS",
            "API base URL: " +
              location.origin +
              " (server IP " +
              data.address +
              ", use the DNS name for HTTPS)",
          ]
        : [
            "VMAN API · SSH tunnel",
            "API base URL: " +
              location.origin +
              " (available on the computer running the SSH forward)",
          ]),
    "Authorization: Bearer " + token,
    "Send that header only to this API. Keep the token private. It expires " +
      new Date(g.expires * 1000).toISOString() +
      ".",
    "",
    "Before creating a VM",
    actor.tail
      ? "For SSH, you need access to " +
        actor.tail +
        " on TCP port 22. VMAN enrolls the VM automatically."
      : "No tailnet is connected. If you need SSH from outside this account’s VM network, stop before creating the VM and ask the owner to connect Tailscale in Settings.",
    "Generate a fresh local Ed25519 key pair once per VM, even if account keys exist. Save the printed directory.",
    'mkdir -p "$HOME/.ssh" && keydir=$(mktemp -d "$HOME/.ssh/vman.XXXXXXXX") &&',
    '  ssh-keygen -q -t ed25519 -N "" -C vman-agent -f "$keydir/id_ed25519" && echo "$keydir"',
    'Stop if key generation fails. Keep the private key local. Replace sshPublicKey with the trimmed single line from "$keydir/id_ed25519.pub". Never send the placeholder.',
    "",
    "Create and start a VM",
    "Use a unique lowercase name. The example shows the maximum size and lifetime. Use the requested values within those limits. Keep the same key pair, body and idempotency key on retries.",
    "POST /v1/vms",
    "Content-Type: application/json",
    "Idempotency-Key: <unique key per VM>",
    JSON.stringify(example),
    "",
    ...(preview
      ? ["Preview stops here. Boot and SSH are simulated."]
      : [
          "Connect to the VM",
          "Save the returned id with the key directory. Poll GET /v1/vms/{id} every 5 seconds for up to 5 minutes. Wait for phase=running and hostKey. On v2 guests also wait for keyStatus=applied. On failure or timeout, report problem and the VM ID.",
          actor.tail
            ? "Wait for a nonempty ip for Tailscale SSH, even if the VM is running. Only a VM in this account can use privateIp instead."
            : "Only from another VM in this account, use privateIp for SSH. There is no Tailscale ip.",
          "Set $ip to the chosen address and $hostKey to the full hostKey from the authenticated GET response. Restore $keydir if needed. Pin the key on first connection. Stop on a mismatch.",
          'test -f "${keydir:?}/known_hosts" || printf "%s %s\\n" "${ip:?}" "${hostKey:?}" > "$keydir/known_hosts"',
          'ssh -F /dev/null -o ConnectTimeout=10 -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$keydir/known_hosts" -o GlobalKnownHostsFile=/dev/null -i "$keydir/id_ed25519" "root@$ip"',
          "Retry briefly while SSH starts. Never disable verification. Token revocation or expiry withdraws its managed SSH grants on v2 guests.",
        ]),
    "",
    "Manage only VMs created with this token. Limit: " +
      g.count +
      " including stopped ones.",
    "GET    /v1/vms              List VMs",
    "GET    /v1/vms/{id}         Inspect a VM",
    ...(g.power
      ? [
          "POST   /v1/vms/{id}/start   Start",
          "POST   /v1/vms/{id}/stop    Stop and keep the disk",
          "POST   /v1/vms/{id}/reboot  Restart",
          'POST   /v1/vms/{id}/cpu-mode  Change while stopped with {"cpuMode":"shared"}',
        ]
      : []),
    ...(g.resize
      ? [
          "POST /v1/vms/{id}/resize  Stop first. Send vcpus, ramGiB and diskGiB. Disk may only grow.",
        ]
      : []),
    ...(g.clone
      ? [
          "POST /v1/vms/{id}/clone   Stop first. Send a new name, fresh sshPublicKey and optional create settings.",
        ]
      : []),
    ...(g.delete
      ? [
          "DELETE /v1/vms/{id}         Delete the VM and its disk only when requested",
        ]
      : []),
    "",
    "Available catalog images: " +
      (images.join(", ") ||
        "none. Ask the owner to install a catalog before creating a VM") +
      ".",
    "Allowed cpuMode values: " +
      modes.join(", ") +
      ". Dedicated mode requests one whole core per vCPU.",
    ...(preview
      ? []
      : [
          "Optional create settings include diskPolicy (guaranteed or thin), restartPolicy (manual or on-failure) and userData (up to 32 KiB of #cloud-config or a #! script). Check initialization for ready or failed.",
        ]),
  ].join("\n");
}
