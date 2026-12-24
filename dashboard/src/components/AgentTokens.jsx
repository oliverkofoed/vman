import React from "react";
import { Badge, Button, Panel, Table, useApp } from "./ui";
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
