import { BootLog, Terminal } from "../components/Guest";
import React from "react";
import { useApp, Overlay } from "../components/ui";
import { ChangeCPU } from "./ChangeCPU";
import { ResizeVM } from "./ResizeVM";
import { CreateVM } from "./CreateVM";
import { AddImage } from "./AddImage";
import { RouteForm } from "./RouteForm";
import { AccountForm } from "./AccountForm";
import { ServerConfig } from "./ServerConfig";
import { SearchDialog } from "./SearchDialog";
import { AgentToken } from "./AgentToken";
import { TokenSecret } from "./TokenSecret";
import { ImageHistory } from "./ImageHistory";
import { Confirm } from "./Confirm";
import { Credential } from "./Credential";

const confirmations = {
  device: [
    "Remove tailnet device",
    "VMAN will request removal from Tailscale and skip enrollment on future boots. Re-enable enrollment here to join again.",
  ],
  suspend: [
    "Suspend account",
    "End dashboard sessions, revoke tokens and withdraw managed SSH keys. Running VMs, public routes, manual keys and tailnet access remain. Resuming restores account keys only.",
  ],
  "revoke-agent": [
    "Revoke agent access",
    "API access ends immediately. Existing VMs keep their expiry. VMAN withdraws this token’s managed SSH grants on supported guests. Independently installed keys and tailnet access remain.",
  ],
  delete: [
    "Delete VM",
    "This permanently removes the VM, its disk and its route memberships.",
  ],
  reset: [
    "Reset demo",
    "All changes will be replaced by the original sample data.",
  ],
  revoke: ["Revoke token", "This token will no longer be available."],
  tail: [
    "Disconnect Tailscale",
    "VMs in this preview will lose their private connection.",
  ],
  "remove-domain": [
    "Disconnect domain",
    "First unpublish any routes using this domain.",
  ],
  "remove-key": [
    "Remove SSH key",
    "Remove this grant from new and existing guests. Offline guests update on boot. Other grants for the same key remain valid.",
  ],
  "remove-image": ["Remove image", "Existing VMs keep their private disks."],
  unpublish: ["Unpublish route", "The target machines will keep running."],
};

export default function Dialogs({ modal }) {
  const { type, props: p } = modal;
  const { close, data } = useApp();
  const titles = {
    create: p.source ? "Clone VM" : "Create VM",
    resize: "Resize VM",
    terminal: "Terminal · " + p.vm?.name,
    boot: "Boot log · " + p.vm?.name,
    "cpu-mode": "Change CPU mode",
    "add-image": "Add image",
    route: p.route ? "Edit route" : "Publish route",
    domain: "Connect domain",
    account: p.account ? "Edit account" : "Add account",
    host: "Configure server",
    key: "Add SSH key",
    tail: "Connect Tailscale",
    agent: "New agent token",
    token: "Create API token",
    secret: data.actor ? "Your API token" : "Your preview token",
    history: "Version history",
    search: "Search VMAN",
  };
  const action = confirmations[p.op];
  const title = type === "confirm" ? action[0] : titles[type];
  function content() {
    switch (type) {
      case "resize":
        return <ResizeVM {...p} />;
      case "terminal":
        return <Terminal {...p} />;
      case "boot":
        return <BootLog {...p} />;
      case "cpu-mode":
        return <ChangeCPU {...p} />;
      case "create":
        return <CreateVM {...p} />;
      case "add-image":
        return <AddImage {...p} />;
      case "route":
        return <RouteForm {...p} />;
      case "account":
        return <AccountForm {...p} />;
      case "host":
        return <ServerConfig />;
      case "search":
        return <SearchDialog />;
      case "agent":
        return <AgentToken {...p} />;
      case "secret":
        return <TokenSecret {...p} />;
      case "history":
        return <ImageHistory {...p} />;
      case "confirm":
        return <Confirm action={action} params={p} />;
      default:
        return <Credential type={type} />;
    }
  }
  return (
    <Overlay
      title={title}
      close={close}
      wide={type === "terminal" || type === "boot"}
    >
      {content()}
    </Overlay>
  );
}
