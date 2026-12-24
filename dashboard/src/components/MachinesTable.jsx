import React from "react";
import { useApp, Table, Meter, OS, duration, cpuLabels } from "./ui";
import { Spark } from "../charts/Performance";
import { vmHistory } from "../charts/metrics";
import { Status, MachineMenu } from "./MachineMenu";

export function MachinesTable({ list, compact = false }) {
  const { data, now, accountById, admin } = useApp();
  return (
    <Table
      cols={[
        "Name",
        "Status",
        "CPU",
        "Memory",
        "Uptime",
        ...(!compact && admin ? ["Account"] : []),
        "",
      ]}
      empty="No virtual machines found."
    >
      {list.map((v, i) => {
        const img = data.images.find((m) => m.id === v.image);
        const history = vmHistory(v, now, "1h", data.events, 28);
        const pts = history.map((sample) => (100 * sample.values[0]) / v.vcpus);
        const load = Math.round(pts.at(-1));
        const ram = +history.at(-1).values[1].toFixed(1);
        const tail = accountById(v.account).tail;
        return (
          <tr
            key={v.id}
            className="clickable"
            onClick={() => (location.hash = "vm/" + v.id)}
          >
            <td>
              <div className="flex">
                <span className="os">
                  <OS os={img?.os} />
                </span>
                <div>
                  <a className="name" href={"#vm/" + v.id}>
                    {v.name}
                  </a>
                  <small className="mono">
                    {v.privateIp
                      ? v.ip || v.privateIp
                      : tail
                        ? v.ip
                        : "No tailnet"}
                  </small>
                </div>
              </div>
            </td>
            <td>
              <Status vm={v} />
            </td>
            <td>
              <div className="cpu-cell">
                {v.started ? (
                  <>
                    <Spark values={pts} />
                    {load}%
                  </>
                ) : (
                  "—"
                )}
              </div>
              {!compact && (
                <small>
                  {v.vcpus} vCPU · {cpuLabels[v.cpuMode || "shared"]}
                </small>
              )}
            </td>
            <td>
              {v.started ? (
                <div className="ram">
                  <Meter value={ram} max={v.ramGiB} color="var(--purple)" />
                  <span>
                    {ram} <em>/ {v.ramGiB} GiB</em>
                  </span>
                </div>
              ) : (
                "—"
              )}
            </td>
            <td>{v.started ? duration(now - v.started) : "—"}</td>
            {!compact && admin && (
              <td>{accountById(v.account).name.split(" ")[0]}</td>
            )}
            <td>
              <MachineMenu vm={v} />
            </td>
          </tr>
        );
      })}
    </Table>
  );
}
