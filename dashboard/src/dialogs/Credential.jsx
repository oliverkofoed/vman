import React from "react";
import { useApp } from "../components/ui";
import { Text, Form } from "./Form";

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
              tail: "Use a Tailscale OAuth client with auth_keys and devices:core write permissions scoped to the VM tag. Each guest receives a single-use key.",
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
