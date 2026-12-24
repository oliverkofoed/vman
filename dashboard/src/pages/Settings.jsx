import React, { useEffect, useState } from "react";
import { Plus, Trash2, KeyRound, Server } from "lucide-react";
import {
  useApp,
  Page,
  Panel,
  Empty,
  Button,
  IconButton,
  OS,
  space,
  hardware,
} from "../components/ui";
import Diagnostics from "../components/Diagnostics";

export function Settings({ id }) {
  useEffect(() => {
    if (id === "storage")
      document
        .querySelector(".diagnostics")
        ?.scrollIntoView?.({ block: "center" });
  }, [id]);
  const { admin, actor, open, data, run } = useApp();
  const [savingStartup, setSavingStartup] = useState(false);
  return (
    <Page title="Settings">
      <Panel title="Private network">
        {data.actor && (
          <div className="list-row">
            VMs in this account can reach each other over TCP and UDP using
            &lt;name&gt;.vman or their private IPs. Other accounts use separate
            networks.
          </div>
        )}
        <div className="list-row">
          <OS os="Tailscale" />
          <div>
            <strong>{actor.tail || "Connect Tailscale"}</strong>
            <small>
              {actor.tail ? "Automatic VM enrollment" : "Disconnected"}
            </small>
          </div>
          <div className="actions">
            {actor.tail && (
              <Button
                onClick={() =>
                  open("confirm", { op: "tail", name: "", label: "tailnet" })
                }
              >
                Disconnect
              </Button>
            )}
            <Button onClick={() => open("tail")}>
              {actor.tail ? "Change" : "Connect"}
            </Button>
          </div>
        </div>
      </Panel>
      <Panel
        title="SSH keys"
        actions={
          <Button icon={Plus} onClick={() => open("key")}>
            Add key
          </Button>
        }
      >
        {actor.keys?.length ? (
          actor.keys.map((k) => (
            <div className="list-row" key={k}>
              <KeyRound size={16} />
              <strong>{k}</strong>
              <IconButton
                icon={Trash2}
                label="Remove key"
                onClick={() => open("confirm", { name: k, op: "remove-key" })}
              />
            </div>
          ))
        ) : (
          <Empty>No SSH keys added</Empty>
        )}
      </Panel>
      {admin && (
        <Panel title="Server settings">
          <div className="list-row">
            <Server size={18} />
            <div>
              <strong>{data.host}</strong>
              <small>
                {(data.hardware || hardware)[0]} logical CPUs ·{" "}
                {data.wholeCores != null && data.wholeCores + " cores · "}
                {(data.hardware || hardware)[1]} GiB RAM ·{" "}
                {space((data.hardware || hardware)[2])} · {data.factor}× shared
                CPU
              </small>
            </div>
            <Button onClick={() => open("host")}>Configure</Button>
          </div>
          <label className="list-row startup-option">
            <input
              type="checkbox"
              aria-label="Start VMAN on boot"
              aria-describedby="startup-detail"
              checked={!!data.startup?.enabled}
              disabled={savingStartup || !!data.startup?.reason}
              onChange={async (event) => {
                setSavingStartup(true);
                try {
                  await run("startup", { enabled: event.target.checked });
                } finally {
                  setSavingStartup(false);
                }
              }}
            />
            <div>
              <strong>Start VMAN on boot</strong>
              <small id="startup-detail">
                {data.startup?.reason ||
                  "Restore running VMs after a host restart. Stopped VMs stay off and expired VMs are removed."}
              </small>
              {data.actor && !data.startup?.reason && (
                <small>
                  {data.startup?.enabled
                    ? "Turning this off leaves running VMs and services online."
                    : "Enabling this installs two systemd services in /etc/systemd/system."}
                </small>
              )}
            </div>
          </label>
        </Panel>
      )}
      {admin && <Diagnostics />}
      {!data.actor && (
        <Panel title="Local preview">
          <div className="list-row">
            <div>
              <strong>Simulated infrastructure</strong>
              <small>
                No real VMs, network changes, accounts or credentials. Tokens
                reset on server restart.
              </small>
            </div>
            {admin && (
              <Button
                variant="danger-text"
                onClick={() =>
                  open("confirm", { op: "reset", name: "preview data" })
                }
              >
                Reset demo
              </Button>
            )}
          </div>
        </Panel>
      )}
    </Page>
  );
}
