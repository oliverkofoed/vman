import React from "react";
import { Ellipsis, Trash2, Globe, Pencil } from "lucide-react";
import { useApp, Table, Badge, Menu, Item, CopyButton } from "./ui";

export function RouteRows({ routes }) {
  const { vms, open, actor, data } = useApp();
  return (
    <Table
      cols={["Public route", "Targets", "Health", ""]}
      empty="No public routes. VMs are private by default."
    >
      {routes.map((r) => {
        const targets = r.targets.map((t) => ({
          ...vms.find((v) => v.id === t.vm),
          port: t.port,
          up: data.actor
            ? data.health[t.vm + ":" + t.port] &&
              vms.some((v) => v.id === t.vm && v.phase === "running")
            : vms.find((v) => v.id === t.vm)?.started,
        }));
        const healthy = targets.filter((t) => t.up).length;
        return (
          <tr key={r.id}>
            <td>
              <div className="flex">
                <Globe size={16} />
                <div>
                  <strong>{r.host}</strong>
                  <span className="mono">{r.path}</span>
                </div>
                <CopyButton text={"https://" + r.host + r.path} />
              </div>
            </td>
            <td>
              {targets.map((t) => (
                <a key={t.id} className="target" href={"#vm/" + t.id}>
                  <i className={t.up ? "online" : "offline"} />
                  {t.name}:{t.port}
                </a>
              ))}
            </td>
            <td>
              <Badge
                tone={
                  !healthy
                    ? "error"
                    : healthy === targets.length
                      ? "ok"
                      : "warn"
                }
              >
                {healthy
                  ? healthy + "/" + targets.length + " healthy"
                  : "503 Offline"}
              </Badge>
            </td>
            <td>
              {actor.id === r.account && (
                <Menu
                  label={"Manage " + r.host + r.path}
                  trigger={<Ellipsis size={18} />}
                >
                  <Item
                    icon={Pencil}
                    onClick={() => open("route", { route: r })}
                  >
                    Edit route
                  </Item>
                  <Item
                    icon={Trash2}
                    danger
                    onClick={() =>
                      open("confirm", {
                        op: "unpublish",
                        name: r.host + r.path,
                        id: r.id,
                      })
                    }
                  >
                    Unpublish
                  </Item>
                </Menu>
              )}
            </td>
          </tr>
        );
      })}
    </Table>
  );
}
