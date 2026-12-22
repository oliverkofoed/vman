import React, { useEffect, useRef, useState } from "react";
import { Check, Clipboard, Plus } from "lucide-react";
import { Badge, Button, Page, Panel, Table, useApp, cpuModes } from "./ui";

function instructions(g, token, actor, data) {
  const tail = actor.tail;
  const example = {
    name: "build-01",
    image:
      data.images.find((m) => m.source === "Catalog")?.id ||
      "<catalog-image-id>",
    vcpus: g.vcpus,
    cpuMode: actor.reserved[0] ? "reserved" : "shared",
    ramGiB: g.ramGiB,
    diskGiB: g.diskGiB,
    ttl: g.lifetime + "h",
  };
  return [
    ...(data.actor && !data.address
      ? [
          "VMAN API · SSH tunnel",
          "API base URL: " +
            location.origin +
            " (available on the computer running the SSH forward)",
        ]
      : data.actor
        ? [
            "VMAN API · HTTPS",
            "API base URL: " +
              location.origin +
              " (server IP " +
              data.address +
              ", use the DNS name for HTTPS)",
          ]
        : [
            "VMAN preview · Simulated VMs only. Run API requests on the VMAN host.",
            "API base URL: " +
              window.location.origin.replace("://localhost:", "://127.0.0.1:") +
              " (loopback only)",
          ]),
    "Authorization: Bearer " + token,
    "Send that header only to this API. Keep the token private. It expires " +
      new Date(g.expires * 1000).toISOString() +
      ".",
    "",
    "Create and start a VM",
    data.actor
      ? "Add sshPublicKey before sending this request unless account keys are configured. Poll GET until phase is running or failed. Check problem on errors."
      : "If you need SSH, add sshPublicKey before sending this request. See SSH steps below.",
    "POST /v1/vms",
    "Content-Type: application/json",
    "Idempotency-Key: <unique key per VM, reused on retries>",
    JSON.stringify(example),
    "Allowed cpuMode values: " +
      cpuModes(actor).join(", ") +
      ". Dedicated mode requests one whole core per vCPU.",
    "",
    "Use a unique lowercase name. Replace {id} below with the returned id.",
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
    ...(data.actor
      ? [
          "Optional create settings include diskPolicy (guaranteed or thin), restartPolicy (manual or on-failure) and userData (up to 32 KiB of #cloud-config or a #! script). Check initialization for ready or failed. Managed SSH grants end with this token on v2 guests.",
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
    "SSH into a VM",
    ...(data.actor
      ? [
          "Your other VMs in this account can reach this VM at <name>.vman or privateIp over TCP and UDP. The private network is scoped to the account.",
        ]
      : [
          "The preview simulates SSH setup. Do not connect to its example IPs.",
        ]),
    "1. Before creation, use a dedicated SSH key pair. If needed, run ssh-keygen -t ed25519 -f ~/.ssh/vman_agent on the agent machine.",
    '2. Add "sshPublicKey" to the POST JSON with the contents of ~/.ssh/vman_agent.pub as a single string. Keep the private key local. The API token cannot authenticate SSH.',
    tail
      ? "3. On a live host, the agent must be allowed to reach the VM on " +
        tail +
        " over TCP port 22. Wait for the VM to join, then read its ip from GET /v1/vms/{id}."
      : "3. No tailnet is connected. Ask the owner to connect one in Settings before creating the VM. The agent must have TCP port 22 access to the VM’s Tailscale ip.",
    "4. Verify the SSH host key against hostKey from GET /v1/vms/{id}. Replace <ip> with that address and run:",
    "   ssh -o IdentitiesOnly=yes -i ~/.ssh/vman_agent root@<ip>",
    "",
    "Only VMs created with this token are accessible. Limit: " +
      g.count +
      " including stopped ones. The example uses the maximum size and lifetime.",
    "Available images: " +
      data.images
        .filter((x) => x.source === "Catalog")
        .map((x) => x.id)
        .join(", ") +
      ".",
  ].join("\n");
}

function date(seconds) {
  return new Date(seconds * 1000).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

export function AgentTokens({ selected, select, busy }) {
  const { actor, data, now, open } = useApp();
  const grants = (data.agents || [])
    .filter((g) => g.account === actor.id)
    .reverse();
  if (!grants.length) return null;
  return (
    <Panel title="Agent tokens">
      <Table
        cols={["Name", "Token prefix", "Created", "Expires", "Status", ""]}
      >
        {grants.map((g) => {
          const status = g.revoked
            ? "Revoked"
            : g.expires <= now
              ? "Expired"
              : "Active";
          const active = status === "Active";
          return (
            <tr key={g.id}>
              <td>
                <strong>{g.name}</strong>
              </td>
              <td className="mono">
                {data.actor ? "vman_" : "vman_demo_"}
                {g.id}••••
              </td>
              <td>{date(g.created)}</td>
              <td>{date(g.expires)}</td>
              <td>
                <Badge tone={active ? "ok" : "muted"}>{status}</Badge>
              </td>
              <td>
                {active && (
                  <div className="actions">
                    {select &&
                      (selected === g.id ? (
                        <Badge dot={false}>Selected</Badge>
                      ) : (
                        <Button disabled={busy} onClick={() => select(g.id)}>
                          Use token
                        </Button>
                      ))}
                    <Button
                      variant="danger-text"
                      onClick={() =>
                        open("confirm", {
                          name: g.name,
                          id: g.id,
                          op: "revoke-agent",
                        })
                      }
                    >
                      Revoke
                    </Button>
                  </div>
                )}
              </td>
            </tr>
          );
        })}
      </Table>
    </Panel>
  );
}

export function AgentAccess() {
  const { actor, data, now, run, notify, open } = useApp();
  const [issued, setIssued] = useState(null);
  const [busy, setBusy] = useState(true);
  const [copied, setCopied] = useState(false);
  const [failed, setFailed] = useState(false);
  const requested = useRef(false);
  const grant = data.agents?.find(
    (g) =>
      g.id === issued?.grant.id &&
      g.account === actor.id &&
      !g.revoked &&
      g.expires > now,
  );
  const text = grant ? instructions(grant, issued.secret, actor, data) : "";
  function display(result) {
    setCopied(false);
    setIssued(result);
    setFailed(result === undefined);
    setBusy(false);
  }
  async function select(id) {
    setBusy(true);
    display(await run("open-agent", { id }));
  }
  useEffect(() => {
    if (requested.current) return;
    requested.current = true;
    select();
  }, []);

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      notify("Select the text and copy it manually.", true);
    }
  }

  return (
    <Page
      title="Agent access"
      subtitle="Tokens last one year. Share these instructions only with a trusted agent."
      actions={
        <>
          <Button
            icon={Plus}
            disabled={busy}
            onClick={() => open("agent", { onCreated: display })}
          >
            New token
          </Button>
          {text && (
            <Button
              disabled={busy}
              variant="primary"
              icon={copied ? Check : Clipboard}
              onClick={copy}
            >
              {copied ? "Copied" : "Copy instructions"}
            </Button>
          )}
        </>
      }
    >
      <AgentTokens selected={grant?.id} select={select} busy={busy} />
      <Panel className="instructions inset">
        {busy ? (
          <p>Preparing instructions…</p>
        ) : failed ? (
          <div className="spread">
            <p>Unable to load agent access.</p>
            <Button onClick={() => select()}>Retry</Button>
          </div>
        ) : text ? (
          <pre>{text}</pre>
        ) : (
          <p>Select an active token or create a new one to get instructions.</p>
        )}
      </Panel>
    </Page>
  );
}
