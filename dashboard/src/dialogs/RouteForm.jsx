import React, { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { useApp, Button, IconButton, Select } from "../components/ui";
import { Text, Form } from "./Form";

export function RouteForm({ route, vm }) {
  const { actor, vms, run, open, data } = useApp();
  const list = vms.filter((v) => v.account === actor.id);
  const [targets, set] = useState(
    route?.targets || [{ vm: vm?.id || list[0]?.id || "", port: 8080 }],
  );
  const change = (i, x) =>
    set(targets.map((t, j) => (i === j ? { ...t, ...x } : t)));
  if (!actor.domains?.length)
    return (
      <div className="fields">
        <p>Connect your Cloudflare domain to publish this service.</p>
        <Button onClick={() => open("domain")}>Connect domain</Button>
      </div>
    );
  return (
    <Form
      label={route ? "Save changes" : "Publish route"}
      disabled={!list.length}
      submit={(f) =>
        run("publish", {
          route: { id: route?.id || "", host: f.host, path: f.path, targets },
        })
      }
    >
      <Text
        label="Public hostname"
        name="host"
        defaultValue={route?.host || "app." + actor.domains[0]}
        hint={"Domains · " + actor.domains.join(", ")}
      />
      <Text label="Path prefix" name="path" defaultValue={route?.path || "/"} />
      <div className="field">
        VM targets
        {list.length ? (
          targets.map((target, i) => (
            <div className="target-row" key={i}>
              <Select
                value={target.vm}
                label="Target machine"
                onChange={(vm) => change(i, { vm })}
              >
                {list.map((v) => (
                  <option
                    disabled={
                      targets.some((t) => t.vm === v.id) && v.id !== target.vm
                    }
                    key={v.id}
                    value={v.id}
                  >
                    {v.name}
                    {v.started ? "" : " (stopped)"}
                  </option>
                ))}
              </Select>
              <input
                aria-label="Port"
                type="number"
                required
                min={1}
                max={65535}
                value={target.port || ""}
                onChange={(e) => change(i, { port: +e.target.value })}
              />
              <IconButton
                icon={Trash2}
                label="Remove target"
                disabled={targets.length === 1}
                onClick={() => set(targets.filter((_, j) => j !== i))}
              />
            </div>
          ))
        ) : (
          <small>Create a VM before publishing.</small>
        )}
        {targets.length < list.length && (
          <Button
            icon={Plus}
            onClick={() =>
              set([
                ...targets,
                {
                  vm: list.find((v) => !targets.some((t) => t.vm === v.id)).id,
                  port: targets[0].port,
                },
              ])
            }
          >
            Add target
          </Button>
        )}
      </div>
      <div className="note">
        HTTPS via Cloudflare Tunnel · Round-robin across healthy targets.
        {!data.actor && "Publishing is simulated."}
      </div>
    </Form>
  );
}
