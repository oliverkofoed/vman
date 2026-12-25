import React from "react";
import { ExternalLink } from "lucide-react";
import { useApp } from "../components/ui";
import { Text, Form } from "./Form";

function ConsoleLink({ page, children }) {
  return (
    <a
      href={`https://console.tailscale.com/admin/${page}`}
      target="_blank"
      rel="noopener noreferrer"
    >
      {children}
      <ExternalLink size={12} aria-hidden="true" />
    </a>
  );
}

function TailscaleSetup({ connected }) {
  return (
    <details className="tailscale-setup" open={!connected}>
      <summary>Set up in the Tailscale admin console</summary>
      <ol>
        <li>
          In <ConsoleLink page="dns">DNS</ConsoleLink>, copy the tailnet name
          ending in <code>.ts.net</code>. Use the tailnet your VMs should join.
        </li>
        <li>
          Open{" "}
          <ConsoleLink page="acls/visual/tags">
            Access controls → Tags
          </ConsoleLink>
          . Choose <strong>Create tag</strong>, enter <code>vman</code> and
          save. Enter <code>tag:vman</code> below, or reuse an existing VM tag.
        </li>
        <li>
          Open{" "}
          <ConsoleLink page="settings/trust-credentials">
            Trust credentials
          </ConsoleLink>{" "}
          and choose <strong>Credential → OAuth</strong>. Enable{" "}
          <strong>Write</strong> for <strong>Auth Keys</strong> and{" "}
          <strong>Devices → Core</strong>. Select the same VM tag for{" "}
          <strong>both</strong>.
        </li>
        <li>
          Choose <strong>Generate credential</strong>. Paste the client ID and
          secret into VMAN before closing that page. The secret is shown only
          once.
        </li>
      </ol>
    </details>
  );
}

export function Credential({ type }) {
  const { data, actor, run } = useApp();
  return (
    <Form
      label={
        {
          key: "Add key",
          tail: "Connect",
          domain: "Connect domain",
          token: "Create token",
        }[type]
      }
      submit={(f) => run(type, data.actor ? f : { name: f.name })}
    >
      {data.actor && type === "tail" && (
        <TailscaleSetup connected={!!actor.tail} />
      )}
      <Text
        label={
          {
            key: "Key label",
            tail: "Tailnet name",
            domain: "Cloudflare domain",
            token: "Token name",
          }[type]
        }
        name="name"
        placeholder={
          {
            key: "MacBook Pro",
            tail: "example.ts.net",
            domain: "example.com",
            token: "CI runner",
          }[type]
        }
        defaultValue={type === "tail" ? actor.tail : undefined}
        autoFocus
      />
      {type === "key" && (
        <label className="field">
          {data.actor ? "OpenSSH public key" : "Sample public key"}
          <textarea name="sshPublicKey" required placeholder="ssh-ed25519 …" />
        </label>
      )}
      {data.actor && type === "tail" && (
        <>
          <Text label="OAuth client ID" name="clientId" autoComplete="off" />
          <Text
            label="OAuth client secret"
            name="value"
            type="password"
            autoComplete="new-password"
          />
          <Text label="Device tag" name="tag" defaultValue="tag:vman" />
        </>
      )}
      {data.actor && type === "domain" && (
        <Text
          label="Cloudflare API token"
          name="value"
          type="password"
          autoComplete="new-password"
        />
      )}
      <div className="note">
        {data.actor
          ? {
              tail: "The OAuth client determines which tailnet your VMs join. For SSH, allow your devices to reach the VM tag on TCP port 22.",
              domain:
                "Grant Zone Read, DNS Edit on this zone and Cloudflare Tunnel Edit on its account.",
              token:
                "Keep this token private. It grants access to this account’s VMs.",
              key: "This public key will be installed on newly created VMs.",
            }[type]
          : type === "token"
            ? "This creates an example token for " + actor.name + "."
            : type === "key"
              ? "Only the label is stored. Use placeholder data."
              : "The preview simulates provider authorization. Do not enter credentials."}
      </div>
    </Form>
  );
}
