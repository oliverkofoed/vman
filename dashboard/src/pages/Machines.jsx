import React, { useState } from "react";
import { useApp, Page, Panel, SearchBox, Select } from "../components/ui";
import { CreateButton } from "../components/CreateButton";
import { AccountsFilter } from "../components/AccountsFilter";
import { MachinesTable } from "../components/MachinesTable";

export function Machines({ id }) {
  const { vms, data } = useApp();
  const [q, setQ] = useState(""),
    [status, setStatus] = useState("All statuses"),
    [acct, setAcct] = useState(id || "");
  const filtered = vms.filter(
    (v) =>
      (!acct || v.account === acct) &&
      [v.name, v.image, v.ip, v.privateIp]
        .join(" ")
        .toLowerCase()
        .includes(q.toLowerCase()) &&
      (status === "All statuses" ||
        (v.phase
          ? v.phase === status.toLowerCase()
          : !!v.started === (status === "Running"))),
  );
  return (
    <Page
      title="Virtual machines"
      subtitle={
        vms.filter((v) => (v.phase ? v.phase === "running" : v.started))
          .length +
        " running · " +
        vms.filter((v) => (v.phase ? v.phase === "stopped" : !v.started))
          .length +
        " stopped"
      }
      actions={<CreateButton />}
    >
      <Panel>
        <div className="toolbar">
          <SearchBox placeholder="Search machines" value={q} set={setQ} />
          <AccountsFilter value={acct} set={setAcct} />
          <Select label="Status" value={status} onChange={setStatus}>
            {[
              "All statuses",
              "Running",
              "Stopped",
              ...(data.actor
                ? ["Starting", "Stopping", "Rebooting", "Deleting", "Failed"]
                : []),
            ].map((t) => (
              <option key={t}>{t}</option>
            ))}
          </Select>
        </div>
        <MachinesTable list={filtered} />
      </Panel>
    </Page>
  );
}
