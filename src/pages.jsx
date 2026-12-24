import React, { useEffect, useState } from "react";
import {
  Plus,
  SquareTerminal,
  CopyPlus,
  UserRoundX,
  UserRoundCheck,
  ArrowRight,
  Ellipsis,
  Play,
  Square,
  RotateCw,
  Trash2,
  ArrowUpRight,
  Camera,
  Download,
  RefreshCw,
  Globe,
  KeyRound,
  SlidersHorizontal,
  Pencil,
  Activity,
  History,
  Server,
  UserRoundPlus,
  Search,
} from "lucide-react";
import {
  useApp,
  isOwner,
  roleLabel,
  Page,
  Panel,
  Empty,
  Table,
  Meter,
  Avatar,
  Button,
  IconButton,
  SearchBox,
  Select,
  Segments,
  Badge,
  Menu,
  Item,
  OS,
  CopyButton,
  resources,
  total,
  time,
  duration,
  space,
  hardware,
  cpuLabels,
  cpuModes,
} from "./ui";
import Performance, { Spark } from "./charts";
import { vmHistory } from "./metrics";
import OverviewCharts from "./OverviewCharts";
import Diagnostics from "./Diagnostics";
import { AgentTokens } from "./agents";

function Create({ options }) {
  const { open, diskBlocked } = useApp();
  return (
    <Button
      icon={Plus}
      variant="primary"
      disabled={diskBlocked}
      onClick={() => open("create", options)}
    >
      Create VM
    </Button>
  );
}
function AccountsFilter({ value, set }) {
  const { data, admin } = useApp();
  return (
    admin && (
      <Select label="Account" value={value} onChange={set}>
        <option value="">All accounts</option>
        {data.accounts.map((a) => (
          <option key={a.id} value={a.id}>
            {a.name}
          </option>
        ))}
      </Select>
    )
  );
}
function Status({ vm }) {
  if (vm.phase)
    return (
      <Badge
        tone={
          vm.phase === "running"
            ? "ok"
            : vm.phase === "failed"
              ? "error"
              : "muted"
        }
      >
        {vm.phase[0].toUpperCase() + vm.phase.slice(1)}
      </Badge>
    );
  return (
    <Badge tone={vm.started ? "ok" : "muted"}>
      {vm.started ? "Running" : "Stopped"}
    </Badge>
  );
}
export function MachineMenu({ vm }) {
  const { run, open, actor, diskBlocked } = useApp();
  return (
    <Menu label={"Actions for " + vm.name} trigger={<Ellipsis size={18} />}>
      <Item icon={ArrowUpRight} onClick={() => (location.hash = "vm/" + vm.id)}>
        View details
      </Item>
      {vm.phase === "running" &&
        actor.id === vm.account &&
        vm.guestVersion >= 2 && (
          <Item icon={SquareTerminal} onClick={() => open("terminal", { vm })}>
            Terminal
          </Item>
        )}
      {(!vm.phase || vm.phase === "stopped") && !vm.started && (
        <>
          <Item icon={SlidersHorizontal} onClick={() => open("resize", { vm })}>
            Resize
          </Item>
          {vm.account === actor.id && (!vm.phase || vm.guestVersion >= 2) && (
            <Item
              disabled={diskBlocked}
              icon={CopyPlus}
              onClick={() => open("create", { source: vm })}
            >
              Clone
            </Item>
          )}
        </>
      )}
      {vm.started ? (
        <>
          <Item icon={RotateCw} onClick={() => run("reboot", { id: vm.id })}>
            Reboot
          </Item>
          <Item icon={Square} onClick={() => run("stop", { id: vm.id })}>
            Stop
          </Item>
        </>
      ) : (
        <Item icon={Play} onClick={() => run("start", { id: vm.id })}>
          Start
        </Item>
      )}
      {actor.id === vm.account && (
        <>
          {(!vm.phase || vm.phase === "stopped") && (
            <Item
              disabled={diskBlocked}
              icon={Camera}
              onClick={() => open("add-image", { vm })}
            >
              Create image
            </Item>
          )}
          <Item icon={Globe} onClick={() => open("route", { vm })}>
            Publish route
          </Item>
        </>
      )}
      <Item
        icon={Trash2}
        danger
        onClick={() =>
          open("confirm", { op: "delete", id: vm.id, name: vm.name })
        }
      >
        Delete VM
      </Item>
    </Menu>
  );
}
function MachinesTable({ list, compact = false }) {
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
export function Overview() {
  const { vms, accountById, admin } = useApp();
  const [filter, set] = useState("");
  const list = vms.filter((v) => !filter || v.account === filter);
  return (
    <Page
      title="Overview"
      actions={
        <>
          <AccountsFilter value={filter} set={set} />
          <Create />
        </>
      }
    >
      <OverviewCharts
        key={filter}
        machines={list}
        account={filter && admin ? accountById(filter) : null}
      />
      <Panel
        title={
          <>
            Virtual machines <span className="count">{list.length}</span>
          </>
        }
        actions={
          <a className="link" href={"#machines" + (filter ? "/" + filter : "")}>
            View all <ArrowRight size={14} />
          </a>
        }
      >
        <MachinesTable compact list={list.slice(0, 5)} />
      </Panel>
    </Page>
  );
}
export function Machines({ id }) {
  const { vms, data } = useApp();
  const [q, setQ] = useState(""),
    [status, setStatus] = useState("All statuses"),
    [acct, setAcct] = useState(id || "");
  const filtered = vms.filter(
    (v) =>
      (!acct || v.account === acct) &&
      [v.name, v.image, v.ip, v.privateIp]
        .join(" ")
        .toLowerCase()
        .includes(q.toLowerCase()) &&
      (status === "All statuses" ||
        (v.phase
          ? v.phase === status.toLowerCase()
          : !!v.started === (status === "Running"))),
  );
  return (
    <Page
      title="Virtual machines"
      subtitle={
        vms.filter((v) => (v.phase ? v.phase === "running" : v.started))
          .length +
        " running · " +
        vms.filter((v) => (v.phase ? v.phase === "stopped" : !v.started))
          .length +
        " stopped"
      }
      actions={<Create />}
    >
      <Panel>
        <div className="toolbar">
          <SearchBox placeholder="Search machines" value={q} set={setQ} />
          <AccountsFilter value={acct} set={setAcct} />
          <Select label="Status" value={status} onChange={setStatus}>
            {[
              "All statuses",
              "Running",
              "Stopped",
              ...(data.actor
                ? ["Starting", "Stopping", "Rebooting", "Deleting", "Failed"]
                : []),
            ].map((t) => (
              <option key={t}>{t}</option>
            ))}
          </Select>
        </div>
        <MachinesTable list={filtered} />
      </Panel>
    </Page>
  );
}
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
export function Images() {
  const { images, admin, actor, open, run, diskBlocked } = useApp();
  const [tab, setTab] = useState("All images"),
    [q, set] = useState("");
  const list = images.filter(
    (i) =>
      (tab === "All images" ||
        (tab === "Cached"
          ? i.cached
          : tab === "Catalog"
            ? i.source === "Catalog"
            : !!i.owner)) &&
      (i.name + " " + i.os).toLowerCase().includes(q.toLowerCase()),
  );
  return (
    <Page
      title="Images"
      subtitle="Download a base image or create a reusable VM template."
      actions={
        <Button
          disabled={diskBlocked}
          icon={Plus}
          variant="primary"
          onClick={() => open("add-image")}
        >
          Add image
        </Button>
      }
    >
      <div className="spread">
        <Segments
          values={["All images", "Cached", "Catalog", "Private"]}
          value={tab}
          onChange={setTab}
        />
        <SearchBox placeholder="Search images" value={q} set={set} />
      </div>
      <div className="image-grid">
        {list.map((i) => (
          <Panel key={i.id} className="image-card">
            <div className="spread">
              <span className="os large">
                <OS os={i.os} size={29} />
              </span>
              <Badge tone={i.cached ? "ok" : "muted"}>
                {i.cached ? "Cached" : "Not cached"}
              </Badge>
            </div>
            <h2>{i.name}</h2>
            <p>
              {i.version} · {i.size} · {i.owner ? "Private" : "Server-wide"}
            </p>
            <div className="spread">
              <span className="flex subtle">{i.source}</span>
              <Menu
                label={"Actions for " + i.name}
                trigger={<Ellipsis size={19} />}
              >
                <Item
                  icon={History}
                  onClick={() => open("history", { image: i })}
                >
                  Version history
                </Item>
                {i.cached && (admin || i.owner === actor.id) && (
                  <>
                    {i.source === "Catalog" && (
                      <Item
                        icon={RefreshCw}
                        disabled={diskBlocked}
                        onClick={() => run("update", { id: i.id })}
                      >
                        Update image
                      </Item>
                    )}
                    <Item
                      icon={Trash2}
                      danger
                      onClick={() =>
                        open("confirm", {
                          name: i.name,
                          id: i.id,
                          op: "remove-image",
                          catalog: i.source === "Catalog",
                        })
                      }
                    >
                      {i.source === "Catalog"
                        ? "Remove from cache"
                        : "Delete image"}
                    </Item>
                  </>
                )}
              </Menu>
            </div>
            {i.cached ? (
              <Button
                disabled={diskBlocked}
                icon={Plus}
                onClick={() => open("create", { image: i })}
              >
                Create VM
              </Button>
            ) : (
              <Button
                icon={Download}
                disabled={diskBlocked}
                onClick={() => run("cache", { id: i.id })}
              >
                Download
              </Button>
            )}
          </Panel>
        ))}
      </div>
      {!list.length && <Empty>No matching images</Empty>}
    </Page>
  );
}
function RouteRows({ routes }) {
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
export function ActivityPage() {
  const { events } = useApp(),
    [q, set] = useState(""),
    [a, setA] = useState("");
  return (
    <Page title="Activity">
      <div className="actions">
        <SearchBox placeholder="Search activity" value={q} set={set} />
        <AccountsFilter value={a} set={setA} />
      </div>
      <ActivityLog
        events={events.filter(
          (e) =>
            (!a || e.account === a) &&
            (e.kind + " " + e.subject).toLowerCase().includes(q.toLowerCase()),
        )}
      />
    </Page>
  );
}
export function Tokens() {
  const { actor, data, open } = useApp();
  const example =
    'curl -H "Authorization: Bearer $VMAN_TOKEN" ' +
    window.location.origin +
    "/v1/vms";
  return (
    <Page
      title="API tokens"
      subtitle="Issue and revoke credentials for your account."
      actions={
        <Button icon={Plus} variant="primary" onClick={() => open("token")}>
          Create token
        </Button>
      }
    >
      <Panel>
        <Table
          cols={["Name", "Token prefix", "Created", ""]}
          empty="No API tokens"
        >
          {data.tokens
            .filter((t) => t.account === actor.id)
            .map((t) => (
              <tr key={t.id}>
                <td>
                  <span className="flex">
                    <KeyRound size={15} />
                    {t.name}
                  </span>
                </td>
                <td className="mono">
                  {data.actor ? "vman_" : "vman_demo_"}
                  {t.id}••••
                </td>
                <td>{time(t.created)}</td>
                <td>
                  <Button
                    variant="danger-text"
                    onClick={() =>
                      open("confirm", { name: t.name, id: t.id, op: "revoke" })
                    }
                  >
                    Revoke
                  </Button>
                </td>
              </tr>
            ))}
        </Table>
      </Panel>
      <AgentTokens />
      <Panel className="inset">
        <h2>List virtual machines</h2>
        <div className="command">
          <code>{example}</code>
          <CopyButton text={example} />
        </div>
        <p>
          New tokens can manage this account’s {data.actor ? "" : "simulated "}
          VMs. Use Agent access for narrower permissions.
        </p>
      </Panel>
    </Page>
  );
}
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
