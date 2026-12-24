import React from "react";
import { Plus, Trash2, Globe } from "lucide-react";
import {
  useApp,
  Page,
  Panel,
  Empty,
  Button,
  IconButton,
  Badge,
  OS,
} from "../components/ui";
import { RouteRows } from "../components/RouteRows";

export function Networking() {
  const { data, actor, open } = useApp();
  return (
    <Page
      title="Networking"
      actions={
        <>
          <Button icon={Plus} onClick={() => open("domain")}>
            Connect domain
          </Button>
          <Button
            icon={Globe}
            variant="primary"
            onClick={() => open(actor.domains?.length ? "route" : "domain")}
          >
            Publish route
          </Button>
        </>
      }
    >
      <Panel className="inset">
        <div className="spread">
          <div className="flex">
            <span className="os large">
              <OS os="Tailscale" size={26} />
            </span>
            <div>
              <h2>{actor.tail || "Tailscale"}</h2>
              <p>
                {actor.tail
                  ? "New VMs automatically join this tailnet."
                  : "Connect your private network."}
              </p>
            </div>
          </div>
          <Button onClick={() => (location.hash = "settings")}>Manage</Button>
        </div>
      </Panel>
      <Panel title="Cloudflare domains">
        {actor.domains?.length ? (
          actor.domains.map((d) => (
            <div className="list-row" key={d}>
              <OS os="Cloudflare" />
              <strong>{d}</strong>
              <Badge>Connected</Badge>
              <IconButton
                label="Disconnect domain"
                icon={Trash2}
                onClick={() =>
                  open("confirm", { name: d, op: "remove-domain" })
                }
              />
            </div>
          ))
        ) : (
          <Empty>Connect a Cloudflare domain to publish web services.</Empty>
        )}
      </Panel>
      <Panel title="Public routes">
        <RouteRows routes={data.routes.filter((r) => r.account === actor.id)} />
      </Panel>
      <p>
        VMAN matches the longest path prefix, then balances requests across
        healthy targets. Stopped machines receive no traffic.
      </p>
    </Page>
  );
}
