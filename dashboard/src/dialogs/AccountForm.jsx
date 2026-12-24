import React, { useState } from "react";
import { useApp, isOwner, Select } from "../components/ui";
import { Text, Form, sizes, Sizing } from "./Form";

export function AccountForm({ account }) {
  const { run, data, actor } = useApp();
  const [reserve, set] = useState(account?.reserved || [false, false, false]);
  const owner = isOwner(account);
  const canSetRole = !owner && account?.id !== actor.id;
  const initialRole = account?.role || "member";
  const [role, setRole] = useState(initialRole);
  const [permission, setPermission] = useState(
    account?.maxCpuMode || (account?.reserved[0] ? "reserved" : "shared"),
  );
  const limit = owner
    ? "dedicated"
    : reserve[0] && permission === "shared"
      ? "reserved"
      : permission;
  return (
    <Form
      label={account ? "Save changes" : "Add account"}
      submit={(f) =>
        run("account", {
          person: {
            id: account?.id || "",
            name: f.name,
            email: f.email,
            role: canSetRole && role !== initialRole ? role : undefined,
            reserved: reserve,
            maxCpuMode: limit,
            ...sizes(f),
          },
        })
      }
    >
      <Text label="Name" name="name" defaultValue={account?.name} />
      <Text
        label="Tailscale identity"
        name="email"
        readOnly={!!account && !!data.actor}
        type="email"
        placeholder="name@example.com"
        defaultValue={account?.email}
      />
      {canSetRole && (
        <label className="field">
          Server role
          <Select label="Server role" value={role} onChange={setRole}>
            <option value="member">Member</option>
            <option value="admin">Server admin</option>
          </Select>
          <small>
            {role === "admin"
              ? "Can grant admin access, change server settings and quotas, and stop or delete anyone’s VMs."
              : "Can manage their own VMs within the limits below."}
          </small>
        </label>
      )}
      <Sizing
        policy={reserve}
        set={set}
        initial={account || { vcpus: 8, ramGiB: 16, diskGiB: 100 }}
      />
      {!owner && (
        <label className="field">
          Allowed CPU modes
          <Select
            label="Allowed CPU modes"
            value={limit}
            onChange={setPermission}
          >
            {!reserve[0] && <option value="shared">Shared only</option>}
            <option value="reserved">Shared and reserved</option>
            <option value="dedicated">Shared, reserved and dedicated</option>
          </Select>
          <small>
            Applies to this account and its API tokens. Dedicated vCPUs also use
            their sibling threads on the host.
          </small>
        </label>
      )}
      <div className="note">
        Reserved capacity is guaranteed. Shared resources depend on pool
        availability.
        {!account &&
          (data.actor
            ? " No email is sent. Share the server and dashboard URL separately."
            : " This demo creates an account without sending email.")}
      </div>
    </Form>
  );
}
