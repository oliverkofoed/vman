import React from "react";
import {
  Plus,
  SquareTerminal,
  CopyPlus,
  Play,
  Square,
  RotateCw,
  SlidersHorizontal,
} from "lucide-react";
import {
  useApp,
  Page,
  Panel,
  Empty,
  Button,
  Select,
  OS,
  CopyButton,
  time,
  duration,
  space,
  cpuLabels,
} from "../components/ui";
import Performance from "../charts/Performance";
import { Status, MachineMenu } from "../components/MachineMenu";
import { RouteRows } from "../components/RouteRows";
import { ActivityLog } from "../components/ActivityLog";

export function Machine({ id }) {
  const { data, vms, accountById, run, now, actor, open, diskBlocked } =
    useApp();
  const vm = vms.find((v) => v.id === id);
  if (!vm)
    return (
      <Empty>
        Machine unavailable. <a href="#machines">All machines</a>
      </Empty>
    );
  const who = accountById(vm.account),
    ssh = vm.sshKeyFingerprint
      ? "ssh -o IdentitiesOnly=yes -i ~/.ssh/vman_agent root@" + vm.ip
      : "ssh root@" + vm.ip;
  const img = data.images.find((m) => m.id === vm.image);
  const routes = data.routes.filter((r) => r.targets.some((t) => t.vm === id));
  return (
    <Page
      title={
        <>
          {vm.name} <Status vm={vm} />
        </>
      }
      actions={
        <>
          <Button
            icon={vm.started ? Square : Play}
            onClick={() => run(vm.started ? "stop" : "start", { id })}
          >
            {vm.started ? "Stop" : "Start"}
          </Button>
          {!!vm.started && (
            <Button icon={RotateCw} onClick={() => run("reboot", { id })}>
              Reboot
            </Button>
          )}
          {!vm.started &&
            (!vm.phase || ["stopped", "failed"].includes(vm.phase)) && (
              <Button
                icon={SlidersHorizontal}
                onClick={() => open("cpu-mode", { vm })}
              >
                Change CPU mode
              </Button>
            )}
          {actor.id === vm.account &&
            vm.phase === "running" &&
            vm.guestVersion >= 2 && (
              <Button
                variant="primary"
                icon={SquareTerminal}
                onClick={() => open("terminal", { vm })}
              >
                Terminal
              </Button>
            )}
          {(!vm.phase || vm.phase === "stopped") && !vm.started && (
            <>
              <Button onClick={() => open("resize", { vm })}>Resize</Button>
              {actor.id === vm.account &&
                (!vm.phase || vm.guestVersion >= 2) && (
                  <Button
                    disabled={diskBlocked}
                    icon={CopyPlus}
                    onClick={() => open("create", { source: vm })}
                  >
                    Clone
                  </Button>
                )}
            </>
          )}
          <MachineMenu vm={vm} />
        </>
      }
    >
      <Panel className="inset">
        <div className="detail-grid">
          {[
            ["Image", img?.name || vm.image],
            ["Allocated", vm.vcpus + " vCPU · " + vm.ramGiB + " GiB RAM"],
            ["CPU mode", cpuLabels[vm.cpuMode || "shared"]],
            ...(vm.pinnedCpus
              ? [
                  [
                    "Pinned host CPUs",
                    vm.pinnedCpus.split(",").join(", ") +
                      " · " +
                      vm.cpuSlots +
                      " threads held",
                  ],
                ]
              : []),
            ["Disk", space(vm.diskGiB) + " · " + (vm.diskPolicy || "thin")],
            ...(vm.diskBytes != null
              ? [
                  [
                    "Host blocks",
                    (vm.diskBytes / 2 ** 30).toFixed(2) +
                      " GiB" +
                      (vm.copyMethod ? " · " + vm.copyMethod : ""),
                  ],
                ]
              : []),
            ...(vm.filesystem ? [["Filesystem", vm.filesystem]] : []),
            ...(vm.initialization
              ? [["Initialization", vm.initialization]]
              : []),
            ...(vm.keyStatus ? [["Managed SSH keys", vm.keyStatus]] : []),
            ["Account", who.name],
            ["Uptime", vm.started ? duration(now - vm.started) : "Stopped"],
            ["Expires", vm.expires ? time(vm.expires) : "Never"],
            ...(vm.privateIp
              ? [["Private network", vm.name + ".vman · " + vm.privateIp]]
              : []),
          ].map(([k, v]) => (
            <div key={k}>
              <small>{k}</small>
              <strong>{v}</strong>
            </div>
          ))}
        </div>
        <div className="command">
          <OS os="Tailscale" size={18} />
          {vm.tailnetDetached ? (
            "Tailnet device removed or pending removal"
          ) : vm.phase && who.tail && vm.started && !vm.ip ? (
            "Waiting for Tailscale"
          ) : !who.tail ? (
            "Connect a tailnet in Settings"
          ) : !vm.started ? (
            "Offline · " + vm.ip
          ) : (
            <>
              <code>{ssh}</code>
              <CopyButton text={ssh} />
              <small>
                {who.tail}
                {!who.keys?.length && !vm.sshKeyFingerprint
                  ? " · SSH key missing"
                  : ""}
              </small>
            </>
          )}
        </div>
        <div className="recovery">
          <label>
            Restart policy{" "}
            <Select
              label="Restart policy"
              value={vm.restartPolicy || "manual"}
              onChange={(restartPolicy) =>
                run("restart-policy", { id, restartPolicy })
              }
            >
              <option value="manual">Manual</option>
              <option value="on-failure">On failure</option>
            </Select>
          </label>
          {vm.phase === "backoff" && (
            <span>
              Attempt {vm.restartAttempts} of 5 in{" "}
              {Math.max(0, vm.retryAt - now)}s
            </span>
          )}
          {["failed", "backoff"].includes(vm.phase) && (
            <Button onClick={() => run("start", { id })}>Retry now</Button>
          )}
          {actor.id === vm.account &&
            who.tail &&
            vm.phase === "stopped" &&
            vm.guestVersion >= 2 && (
              <Button
                onClick={() =>
                  vm.tailnetDetached
                    ? run("device", { id, enabled: true })
                    : open("confirm", {
                        op: "device",
                        enabled: false,
                        name: vm.name,
                        id,
                      })
                }
              >
                {vm.tailnetDetached
                  ? "Join tailnet on start"
                  : "Remove tailnet device"}
              </Button>
            )}
          {data.actor && actor.id === vm.account && (
            <Button onClick={() => open("boot", { vm })}>Boot log</Button>
          )}
        </div>
        {vm.lastExit && vm.phase === "running" && (
          <small>Last exit · {vm.lastExit}</small>
        )}
        {vm.keyStatus === "unsupported" && (
          <div className="note">
            This guest lacks live key removal, cloning and the terminal. Migrate
            to a fresh VM from a v2 catalog image to enable them.
          </div>
        )}
        {vm.started && vm.phase === "running" && (
          <small>
            Stop this VM to resize it
            {vm.guestVersion >= 2 ? " or make a clone" : ""}.
          </small>
        )}
        {vm.problem && <div className="error-box">{vm.problem}</div>}
        {vm.hostKey && (
          <div className="command">
            <code>SSH host key · {vm.hostKey}</code>
            <CopyButton text={vm.hostKey} />
          </div>
        )}
        {vm.sshKeyFingerprint && (
          <small className="mono" style={{ overflowWrap: "anywhere" }}>
            Agent public key · {vm.sshKeyFingerprint}
            {!data.actor && " · Simulated SSH setup"}
          </small>
        )}
      </Panel>
      <Performance vm={vm} />
      <Panel
        title="Public routes"
        actions={
          actor.id === vm.account && (
            <Button icon={Plus} onClick={() => open("route", { vm })}>
              Publish route
            </Button>
          )
        }
      >
        <RouteRows routes={routes} />
      </Panel>
      <ActivityLog events={data.events.filter((e) => e.ref === id)} />
    </Page>
  );
}
