import React from "react";
import { Activity } from "lucide-react";
import { useApp, Panel, Table, time } from "./ui";

export function ActivityLog({ events }) {
  const { accountById } = useApp();
  return (
    <Panel title="Activity log">
      <Table
        cols={["Event", "Resource", "Account", "Time"]}
        empty="No events yet"
      >
        {events.map((e, i) => (
          <tr key={i}>
            <td>
              <div className="flex">
                <Activity size={15} />
                {e.kind}
              </div>
            </td>
            <td>{e.subject || "—"}</td>
            <td>{accountById(e.account)?.name}</td>
            <td>{time(e.time)}</td>
          </tr>
        ))}
      </Table>
    </Panel>
  );
}
