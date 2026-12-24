import React, { useState } from "react";
import {
  UserRoundX,
  UserRoundCheck,
  SlidersHorizontal,
  Pencil,
  Activity,
  UserRoundPlus,
} from "lucide-react";
import {
  useApp,
  isOwner,
  roleLabel,
  Page,
  Panel,
  Table,
  Avatar,
  Button,
  IconButton,
  Badge,
  resources,
  total,
  hardware,
  cpuModes,
} from "../components/ui";
import OverviewCharts from "../charts/OverviewCharts";

export function Accounts() {
  const { data, vms, open, accountById, run, actor } = useApp();
  const [selected, set] = useState("");
  const account = accountById(selected);
  return (
    <Page
      title="Accounts"
      actions={
        <Button
          variant="primary"
          icon={UserRoundPlus}
          onClick={() => open("account")}
        >
          Add account
        </Button>
      }
    >
      <Panel
        title="Host capacity"
        actions={
          <Button icon={SlidersHorizontal} onClick={() => open("host")}>
            Configure
          </Button>
        }
      >
        <div className="capacity">
          {resources.map((k, i) => {
            const held = data.accounts.reduce(
                (n, a) => n + (a.reserved[i] ? a[k] : 0),
                0,
              ),
              res = data.reserve[k],
              active = i
                ? 0
                : vms.reduce((n, v) => {
                    if (!v.started || v.cpuMode === "shared") return n;
                    const covered = data.accounts.find(
                      (a) => a.id === v.account,
                    )?.reserved[0]
                      ? v.vcpus
                      : 0;
                    return n + (v.cpuSlots || v.vcpus) - covered;
                  }, 0),
              pool =
                ((data.hardware || hardware)[i] - held - active - res) *
                (i ? 1 : data.factor);
            return (
              <div key={k}>
                <strong>
                  {(data.hardware || hardware)[i]}{" "}
                  {["logical CPUs", "GiB RAM", "GiB disk"][i]}
                  {!i &&
                    data.wholeCores != null &&
                    " · " + data.wholeCores + " cores"}
                </strong>
                <div className="track">
                  <span
                    style={{
                      width: (100 * res) / (data.hardware || hardware)[i] + "%",
                    }}
                  />
                  <span
                    style={{
                      width:
                        (100 * (held + active)) /
                          (data.hardware || hardware)[i] +
                        "%",
                    }}
                  />
                </div>
                <small>
                  {res} host · {held + active} reserved · {pool} shared{" "}
                  {i ? "" : "vCPUs (" + data.factor + "×)"}
                </small>
              </div>
            );
          })}
        </div>
      </Panel>
      <Panel title="Account limits">
        <div className="note">
          Disk quotas limit allocations. Unused quotas do not reserve host
          blocks. Guaranteed disks reserve their full size. Thin disks can run
          out of space.
          {data.freeBytes != null &&
            " Host free space · " +
              (data.freeBytes / 2 ** 30).toFixed(1) +
              " GiB"}
        </div>
        <Table cols={["Account", "vCPUs", "RAM (GiB)", "Disk (GiB)", ""]}>
          {data.accounts.map((a) => {
            const list = vms.filter((v) => v.account === a.id);
            return (
              <tr key={a.id}>
                <td>
                  <div className="flex">
                    <Avatar name={a.name} />
                    <div>
                      <strong>
                        {a.name}{" "}
                        {(isOwner(a) || a.role === "admin") && (
                          <Badge tone="muted" dot={false}>
                            {roleLabel(a)}
                          </Badge>
                        )}
                        {a.suspended ? " · Suspended" : ""}
                      </strong>
                      <small>{a.email}</small>
                    </div>
                  </div>
                </td>
                {resources.map((k, i) => (
                  <td key={k}>
                    {total(list, k)} <em>/ {a[k]}</em>
                    <small>
                      {a.reserved[i] ? "Reserved" : "Shared"}
                      {i === 2 && (
                        <>
                          {" "}
                          ·{" "}
                          {total(
                            list.filter(
                              (v) =>
                                v.diskPolicy === "guaranteed" && v.diskReady,
                            ),
                            k,
                          )}{" "}
                          guaranteed ·{" "}
                          {(
                            list.reduce((n, v) => n + (v.diskBytes || 0), 0) /
                            2 ** 30
                          ).toFixed(1)}{" "}
                          on disk
                        </>
                      )}
                      {i === 0 &&
                        cpuModes(a).includes("dedicated") &&
                        " · Dedicated allowed"}
                    </small>
                  </td>
                ))}
                <td>
                  <div className="actions">
                    {a.id !== actor.id && !isOwner(a) && (
                      <IconButton
                        icon={a.suspended ? UserRoundCheck : UserRoundX}
                        label={(a.suspended ? "Resume " : "Suspend ") + a.name}
                        onClick={() =>
                          a.suspended
                            ? run("suspend", { id: a.id, enabled: false })
                            : open("confirm", {
                                op: "suspend",
                                name: a.name,
                                id: a.id,
                                enabled: true,
                              })
                        }
                      />
                    )}
                    <IconButton
                      label={"Edit " + a.name}
                      icon={Pencil}
                      onClick={() => open("account", { account: a })}
                    />
                    <IconButton
                      label="View performance"
                      icon={Activity}
                      aria-expanded={a.id === selected}
                      onClick={() => set(a.id === selected ? "" : a.id)}
                    />
                  </div>
                </td>
              </tr>
            );
          })}
        </Table>
      </Panel>
      {account && (
        <>
          <h2>{account.name}</h2>
          <OverviewCharts
            key={account.id}
            machines={vms.filter((v) => v.account === account.id)}
            account={account}
          />
        </>
      )}
    </Page>
  );
}
