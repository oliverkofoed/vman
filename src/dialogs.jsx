import { BootLog, Terminal } from "./Guest";
import React, { useState } from "react";
import {
  Check,
  CloudDownload,
  ChevronRight,
  Plus,
  Trash2,
  Search,
  Upload,
} from "lucide-react";
import {
  useApp,
  isOwner,
  Button,
  IconButton,
  OS,
  Select,
  Segments,
  Overlay,
  SearchBox,
  CopyButton,
  resources,
  units,
  total,
  Badge,
  Empty,
  hardware,
  cpuModes,
  cpuLabels,
} from "./ui";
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
function Text({ label, hint, ...props }) {
  return (
    <label className="field">
      {label}
      <input required {...props} />
      {hint && <small>{hint}</small>}
    </label>
  );
}
function Form({ children, submit, label, danger, disabled }) {
  const { close } = useApp();
  const [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function save(e) {
    e.preventDefault();
    if (busy || disabled) return;
    setError("");
    setBusy(true);
    try {
      await submit(Object.fromEntries(new FormData(e.currentTarget)));
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <form onSubmit={save}>
      <div className="fields">
        {children}
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
      </div>
      <div className="modal-actions">
        <Button onClick={close}>Cancel</Button>
        <Button
          disabled={busy || disabled}
          variant={danger ? "danger" : "primary"}
          type="submit"
        >
          {busy ? "Saving…" : label}
        </Button>
      </div>
    </form>
  );
}
const sizes = (f) =>
  Object.fromEntries(resources.map((k) => [k, Number(f[k])]));
function Sizing({ initial, minimum = 4, host = false, policy, set }) {
  const { data } = useApp();
  return (
    <div className={policy ? "policy" : "sizing"}>
      {resources.map((k, i) => (
        <div key={k}>
          <Text
            label={units[i]}
            name={k}
            type="number"
            min={host ? 0 : i === 2 && !policy ? minimum : 1}
            max={
              policy
                ? (data.hardware || hardware)[i] * 4
                : Math.max(
                    host ? initial[k] : i === 2 ? minimum : 1,
                    (data.hardware || hardware)[i],
                  )
            }
            defaultValue={initial[k]}
          />
          {policy && (
            <Segments
              label={units[i] + " policy"}
              value={policy[i] ? "Reserved" : "Shared"}
              values={["Shared", "Reserved"]}
              onChange={(v) =>
                set(policy.map((b, j) => (j === i ? v === "Reserved" : b)))
              }
            />
          )}
        </div>
      ))}
    </div>
  );
}
function CPUChoice({ account, mode, set }) {
  const { data } = useApp();
  const modes = cpuModes(account);
  return (
    <div className="field cpu-choice">
      CPU mode
      <Segments
        label="CPU mode"
        values={modes.map((m) => cpuLabels[m])}
        value={cpuLabels[mode]}
        onChange={(v) => set(v.toLowerCase())}
      />
      <small>
        {mode === "dedicated"
          ? data.wholeCores === 0
            ? "No complete cores are available on this host."
            : "One core per vCPU. VMAN keeps sibling threads out of other VMs and prefers one NUMA node."
          : mode === "reserved"
            ? "Each vCPU reserves a slot in a separate CPU pool. Linux schedules the work."
            : "Shares host CPUs with other VMs. The shared pool allows " +
              data.factor +
              "× allocation."}
      </small>
    </div>
  );
}

function ChangeCPU({ vm }) {
  const { accountById, run } = useApp();
  const account = accountById(vm.account);
  const [mode, set] = useState(
    cpuModes(account).includes(vm.cpuMode) ? vm.cpuMode : "shared",
  );
  return (
    <Form
      label="Save changes"
      submit={() => run("cpu-mode", { id: vm.id, cpuMode: mode })}
    >
      <CPUChoice account={account} mode={mode} set={set} />
      <div className="note">
        {vm.name} needs {vm.vcpus} vCPUs. VMAN assigns CPUs when the VM starts.
      </div>
    </Form>
  );
}

function DiskOptions({ policy, set, locked, amount, copy }) {
  return (
    <label className="field">
      Disk allocation
      <Select label="Disk allocation" value={policy} onChange={set}>
        <option value="guaranteed">Guaranteed · preallocate full disk</option>
        {!locked && <option value="thin">Thin · allocate on write</option>}
      </Select>
      <small>
        {policy === "guaranteed"
          ? "Private copy · " + amount + " GiB of working space for a new disk."
          : (copy ? "Try copy-on-write, otherwise copy the disk. " : "") +
            "Writes can fail if the host fills up."}{" "}
        The full disk counts against quota.
      </small>
    </label>
  );
}
function Resize({ vm }) {
  const { accountById, run, vms, diskBlocked } = useApp(),
    a = accountById(vm.account);
  const [mode, setMode] = useState(vm.cpuMode || "shared"),
    [policy, setPolicy] = useState(vm.diskPolicy || "thin"),
    [disk, setDisk] = useState(vm.diskGiB);
  const [key] = useState(() => crypto.randomUUID());
  const remaining =
    a.diskGiB -
    total(
      vms.filter((v) => v.account === a.id),
      "diskGiB",
    );
  return (
    <Form
      label="Resize VM"
      disabled={
        disk < vm.diskGiB ||
        disk > vm.diskGiB + remaining ||
        (diskBlocked &&
          (disk !== vm.diskGiB || policy !== (vm.diskPolicy || "thin")))
      }
      submit={(f) =>
        run(
          "resize",
          { id: vm.id, ...sizes(f), cpuMode: mode, diskPolicy: policy },
          key,
        )
      }
    >
      <div className="note">
        {vm.name} · {vm.vcpus} vCPU · {vm.ramGiB} GiB RAM · {vm.diskGiB} GiB
        disk
      </div>
      <div
        onChange={(e) => {
          if (e.target.name === "diskGiB") setDisk(Number(e.target.value));
        }}
      >
        <Sizing initial={vm} minimum={vm.diskGiB} />
      </div>
      <small>
        {diskBlocked
          ? "Disk changes are paused. You can still change CPU and RAM."
          : "Disk can only grow."}{" "}
        {remaining + vm.diskGiB - disk} GiB quota left after resizing. CPU and
        RAM are checked again at start.
      </small>
      <CPUChoice account={a} mode={mode} set={setMode} />
      <DiskOptions
        policy={policy}
        set={setPolicy}
        amount={disk}
        locked={vm.diskPolicy === "guaranteed"}
        copy
      />
    </Form>
  );
}
function Create({ image, source }) {
  const { images, actor, run, vms, data, diskBlocked } = useApp();
  const [cpuMode, setMode] = useState(
    source?.cpuMode || (actor.reserved[0] ? "reserved" : "shared"),
  );
  const [keyNames, setKeys] = useState(actor.keys || []);
  const [diskPolicy, setPolicy] = useState("guaranteed"),
    [disk, setDisk] = useState(source?.diskGiB || Math.min(30, actor.diskGiB)),
    [restartPolicy, setRestart] = useState("manual");
  const [choice, choose] = useState(
      source ? { id: source.image } : image || images[0],
    ),
    [ttl, setTtl] = useState("");
  const [key] = useState(() => crypto.randomUUID());
  const remaining = resources.map(
    (k, i) =>
      actor[k] -
      total(
        vms.filter((v) => v.account === actor.id),
        k,
      ),
  );
  return (
    <Form
      label={source ? "Clone VM" : "Create VM"}
      disabled={
        !choice ||
        (cpuMode === "dedicated" && data.wholeCores === 0) ||
        diskBlocked ||
        !!data.unavailable ||
        (!!data.actor && !keyNames.length)
      }
      submit={async (f) => {
        const v = await run(
          source ? "clone" : "create",
          {
            name: f.name,
            id: source?.id,
            image: choice.id,
            ...sizes(f),
            cpuMode,
            ttl,
            diskPolicy,
            restartPolicy,
            userData: f.userData,
            keyNames,
          },
          key,
        );
        location.hash = "vm/" + v.id;
      }}
    >
      <Text
        autoFocus
        label={"Machine name · " + actor.name}
        name="name"
        placeholder="e.g. web-03"
        defaultValue={source ? source.name + "-copy" : ""}
        pattern="[a-z0-9][a-z0-9\-]*"
        maxLength={63}
      />
      {data.actor && !actor.keys?.length && (
        <div className="note">
          Add a public SSH key in <a href="#settings">Settings</a> before
          creating your first VM.
        </div>
      )}
      {data.actor && !actor.tail && (
        <div className="note">
          Use the terminal or connect from another VM in this account. To SSH
          from your computer, connect Tailscale in{" "}
          <a href="#settings">Settings</a> first.
        </div>
      )}
      {diskBlocked && (
        <div className="error-box">
          New disks are paused until the server has enough free space.
        </div>
      )}
      {!choice && <p>No images installed. Add an image on the Images page.</p>}
      {source ? (
        <div className="note">
          Copy the stopped disk of <strong>{source.name}</strong>. The clone
          gets fresh identities, account SSH keys and no routes. Application
          files and manually stored credentials can carry over.
        </div>
      ) : (
        <div className="field">
          Image
          <div className="chooser">
            {images.map((m) => (
              <button
                type="button"
                className={choice.id === m.id ? "selected" : ""}
                key={m.id}
                onClick={() => choose(m)}
              >
                <OS os={m.os} />
                <span>
                  {m.name}
                  <small>{m.cached ? "Cached" : "Download · " + m.size}</small>
                </span>
                {choice.id === m.id && <Check size={15} />}
              </button>
            ))}
          </div>
        </div>
      )}
      <div
        onChange={(e) => {
          if (e.target.name === "diskGiB") setDisk(Number(e.target.value));
        }}
      >
        <Sizing
          minimum={source?.diskGiB}
          initial={
            source || {
              vcpus: Math.min(2, actor.vcpus),
              ramGiB: Math.min(4, actor.ramGiB),
              diskGiB: Math.min(30, actor.diskGiB),
            }
          }
        />
        <small className="help">
          Remaining quota · {remaining[0]} vCPUs · {remaining[1]} GiB RAM ·{" "}
          {remaining[2]} GiB disk
        </small>
      </div>
      <CPUChoice account={actor} mode={cpuMode} set={setMode} />
      <DiskOptions
        policy={diskPolicy}
        set={setPolicy}
        amount={disk}
        copy={!!source && source.diskPolicy !== "guaranteed"}
      />
      <label className="field">
        Automatic recovery
        <Select
          label="Automatic recovery"
          value={restartPolicy}
          onChange={setRestart}
        >
          <option value="manual">Manual restart</option>
          <option value="on-failure">
            Restart on failure · up to 5 attempts
          </option>
        </Select>
      </label>
      <label className="field">
        Lifetime
        <Select label="Lifetime" value={ttl} onChange={setTtl}>
          <option value="">Until deleted</option>
          {["15m", "1h", "2h", "6h", "24h", "168h"].map((t) => (
            <option key={t} value={t}>
              Delete after {t === "168h" ? "7 days" : t}
            </option>
          ))}
        </Select>
      </label>
      {data.actor && !!actor.keys?.length && (
        <details className="provision">
          <summary>
            Managed SSH access · {keyNames.length} of {actor.keys.length} keys
          </summary>
          {actor.keys.map((k) => (
            <label key={k} className="list-row">
              <input
                type="checkbox"
                checked={keyNames.includes(k)}
                onChange={(e) =>
                  setKeys(
                    e.target.checked
                      ? [...keyNames, k]
                      : keyNames.filter((i) => i !== k),
                  )
                }
              />
              {k}
            </label>
          ))}
          {!keyNames.length && <small>Choose at least one key.</small>}
        </details>
      )}
      <details className="provision">
        <summary>Advanced · Cloud-init</summary>
        <label className="field">
          First-boot user data
          <textarea
            name="userData"
            rows={7}
            maxLength={32768}
            spellCheck={false}
            placeholder={"#cloud-config\npackages:\n  - git"}
          />
          <small>
            Up to 32 KiB of cloud-config or a #! script. Guest root can read it.
            Avoid long-lived secrets.
          </small>
        </label>
      </details>
      <div className="note flex">
        <OS os="Tailscale" size={18} />
        {actor.tail ? "Auto-join " + actor.tail : "No tailnet connected"} ·{" "}
        {keyNames.length} SSH keys
      </div>
    </Form>
  );
}
function AddImage({ vm }) {
  const { vms, actor, admin, images, run, data, diskBlocked } = useApp();
  const own = vms.filter(
    (v) => v.account === actor.id && (!data.actor || v.phase === "stopped"),
  );
  const [mode, set] = useState(vm ? "From VM" : "Catalog"),
    [id, pick] = useState(vm?.id || own[0]?.id || ""),
    [visibility, setVis] = useState("Private");
  const [format, fmt] = useState("URL");
  const catalog = images.filter((i) => i.source === "Catalog");
  return (
    <>
      <div className="tabs">
        <Segments
          values={["Catalog", "Import", "From VM"]}
          value={mode}
          onChange={set}
        />
      </div>
      {diskBlocked && (
        <div className="error-box">
          New images are paused until the server has enough free space.
        </div>
      )}
      {mode === "Catalog" ? (
        <div className="fields">
          {catalog.map((i) => (
            <div key={i.id} className="spread">
              <span className="flex">
                <OS os={i.os} />
                <span>
                  {i.name}
                  <small>
                    {i.version} · {i.size}
                  </small>
                </span>
              </span>
              {i.cached ? (
                <Badge>Cached</Badge>
              ) : (
                <Button
                  disabled={diskBlocked}
                  icon={CloudDownload}
                  onClick={() => run("cache", { id: i.id })}
                >
                  Download
                </Button>
              )}
            </div>
          ))}
        </div>
      ) : (
        <Form
          label={mode === "Import" ? "Import image" : "Create image"}
          disabled={diskBlocked || (mode === "From VM" && !id)}
          submit={(f) =>
            run(mode === "Import" ? "import" : "snapshot", {
              name: f.name,
              id,
              public: visibility === "Server-wide" && mode === "Import",
              ...(data.actor && mode === "Import"
                ? { file: f.file, url: f.url, sha256: f.sha256 }
                : {}),
            })
          }
        >
          {mode === "From VM" ? (
            <label className="field">
              Source VM
              <Select label="Source VM" value={id} onChange={pick}>
                {own.map((v) => (
                  <option key={v.id} value={v.id}>
                    {v.name}
                  </option>
                ))}
              </Select>
              {!own.length && <small>Stop a VM to capture it.</small>}
            </label>
          ) : (
            <>
              <Segments
                values={["URL", "Upload"]}
                value={format}
                onChange={fmt}
              />
              {format === "URL" ? (
                <Text
                  label="Image URL"
                  name="url"
                  type="url"
                  placeholder="https://example.com/image.ext4"
                />
              ) : (
                <Text
                  label="Image file"
                  name="file"
                  type="file"
                  accept=".ext4,.img,.gz"
                />
              )}
            </>
          )}
          {data.actor && mode === "Import" && (
            <Text
              label="SHA-256 of the uncompressed image"
              name="sha256"
              pattern="[a-f0-9]{64}"
            />
          )}
          <Text label="Image name" name="name" placeholder="e.g. devbox-v2" />
          {admin && mode === "Import" && (
            <div className="field">
              Visibility
              <Segments
                value={visibility}
                values={["Private", "Server-wide"]}
                onChange={setVis}
              />
            </div>
          )}
          <div className="note">
            {data.actor
              ? mode === "Import"
                ? "Use a VMAN-compatible raw ext4 image with the guest service installed. Gzip is supported."
                : "Private snapshot of a stopped disk. It may contain application secrets and old credentials."
              : "Preview only. VMAN adds a simulated image to the catalog. No files are transferred or disks copied."}
          </div>
        </Form>
      )}
    </>
  );
}
function RouteForm({ route, vm }) {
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
function Person({ account }) {
  const { run, data, actor } = useApp();
  const [reserve, set] = useState(account?.reserved || [false, false, false]);
  const owner = isOwner(account);
  const canSetRole = !owner && account?.id !== actor.id;
  const initialRole = account?.role || "member";
  const [role, setRole] = useState(initialRole);
  const [permission, setPermission] = useState(
    account?.maxCpuMode || (account?.reserved[0] ? "reserved" : "shared"),
  );
  const limit = owner
    ? "dedicated"
    : reserve[0] && permission === "shared"
      ? "reserved"
      : permission;
  return (
    <Form
      label={account ? "Save changes" : "Add account"}
      submit={(f) =>
        run("account", {
          person: {
            id: account?.id || "",
            name: f.name,
            email: f.email,
            role: canSetRole && role !== initialRole ? role : undefined,
            reserved: reserve,
            maxCpuMode: limit,
            ...sizes(f),
          },
        })
      }
    >
      <Text label="Name" name="name" defaultValue={account?.name} />
      <Text
        label="Tailscale identity"
        name="email"
        readOnly={!!account && !!data.actor}
        type="email"
        placeholder="name@example.com"
        defaultValue={account?.email}
      />
      {canSetRole && (
        <label className="field">
          Server role
          <Select label="Server role" value={role} onChange={setRole}>
            <option value="member">Member</option>
            <option value="admin">Server admin</option>
          </Select>
          <small>
            {role === "admin"
              ? "Can grant admin access, change server settings and quotas, and stop or delete anyone’s VMs."
              : "Can manage their own VMs within the limits below."}
          </small>
        </label>
      )}
      <Sizing
        policy={reserve}
        set={set}
        initial={account || { vcpus: 8, ramGiB: 16, diskGiB: 100 }}
      />
      {!owner && (
        <label className="field">
          Allowed CPU modes
          <Select
            label="Allowed CPU modes"
            value={limit}
            onChange={setPermission}
          >
            {!reserve[0] && <option value="shared">Shared only</option>}
            <option value="reserved">Shared and reserved</option>
            <option value="dedicated">Shared, reserved and dedicated</option>
          </Select>
          <small>
            Applies to this account and its API tokens. Dedicated vCPUs also use
            their sibling threads on the host.
          </small>
        </label>
      )}
      <div className="note">
        Reserved capacity is guaranteed. Shared resources depend on pool
        availability.
        {!account &&
          (data.actor
            ? " No email is sent. Share the server and dashboard URL separately."
            : " This demo creates an account without sending email.")}
      </div>
    </Form>
  );
}
function Config() {
  const { data, run } = useApp();
  const [factor, set] = useState(data.factor);
  return (
    <Form
      label="Save changes"
      submit={(f) =>
        run("host", {
          ...sizes(f),
          name: f.name,
          factor: +factor,
          diskLimits: {
            warningGiB: +f.warningGiB,
            criticalGiB: +f.criticalGiB,
          },
        })
      }
    >
      <Text label="Server name" name="name" defaultValue={data.host} />
      <div className="field">
        Reserve for host
        <Sizing initial={data.reserve} host />
      </div>
      <div className="field">
        Disk pressure protection
        <div className="disk-limits">
          <Text
            type="number"
            label="Warning (GiB)"
            min={2}
            name="warningGiB"
            defaultValue={data.diskLimits?.warningGiB ?? 10}
          />
          <Text
            type="number"
            label="Critical (GiB)"
            min={1}
            name="criticalGiB"
            defaultValue={data.diskLimits?.criticalGiB ?? 4}
          />
        </div>
        <small>
          After host and pending reservations, warn below the first threshold
          and keep the critical amount free. Existing VMs stay online.
        </small>
      </div>
      <label className="field">
        Shared CPU overcommit
        <Select label="CPU overcommit" value={factor} onChange={set}>
          {[1, 2, 3, 4].map((f) => (
            <option key={f} value={f}>
              {f}×
            </option>
          ))}
        </Select>
      </label>
      <div className="note">
        RAM and disk stay within physical capacity. Reserved account limits are
        excluded from the shared pool.
      </div>
    </Form>
  );
}
function SearchDialog() {
  const { vms, images, pages, close, open, diskBlocked } = useApp();
  const [q, set] = useState("");
  const results = [
    ...pages.map((p) => ({ name: p.title, to: p.id, type: "Page" })),
    ...vms.map((v) => ({
      name: v.name,
      to: "vm/" + v.id,
      type: "VM",
      ip: v.ip,
    })),
    ...(diskBlocked ? [] : images).map((i) => ({
      name: i.name,
      image: i,
      type: "Launch image",
    })),
  ].filter((o) =>
    (o.name + " " + (o.ip || "")).toLowerCase().includes(q.toLowerCase()),
  );
  function pick(r) {
    if (!r) return;
    if (r.image) open("create", { image: r.image });
    else {
      location.hash = r.to;
      close();
    }
  }
  return (
    <div className="fields">
      <SearchBox
        placeholder="Search pages, VMs and images"
        value={q}
        set={set}
        autoFocus
        onKeyDown={(e) => {
          if (e.key === "Enter") pick(results[0]);
        }}
      />
      <div className="results">
        {results.map((r, i) => (
          <button
            type="button"
            className="item"
            key={i}
            onClick={() => pick(r)}
          >
            {r.name}
            <small>{r.type}</small>
            <ChevronRight size={14} />
          </button>
        ))}
        {!results.length && <Empty>No results</Empty>}
      </div>
    </div>
  );
}
export default function Dialogs({ modal }) {
  const { type, props: p } = modal;
  const { run, close, actor, data } = useApp();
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
        return <Resize {...p} />;
      case "terminal":
        return <Terminal {...p} />;
      case "boot":
        return <BootLog {...p} />;
      case "cpu-mode":
        return <ChangeCPU {...p} />;
      case "create":
        return <Create {...p} />;
      case "add-image":
        return <AddImage {...p} />;
      case "route":
        return <RouteForm {...p} />;
      case "account":
        return <Person {...p} />;
      case "host":
        return <Config />;
      case "search":
        return <SearchDialog />;
      case "agent":
        return (
          <Form
            label="Create token"
            submit={async (f) => {
              const result = await run(
                "agent",
                data.actor
                  ? {
                      grant: {
                        name: f.name,
                        ...sizes(f),
                        lifetime: +f.lifetime,
                        count: +f.count,
                        power: !!f.power,
                        clone: !!f.clone,
                        resize: !!f.resize,
                        delete: !!f.delete,
                      },
                    }
                  : { name: f.name },
              );
              p.onCreated(result);
            }}
          >
            <Text
              autoFocus
              label="Token name"
              name="name"
              placeholder="Build agent"
              maxLength={60}
            />
            {data.actor && (
              <>
                <Sizing
                  initial={{
                    vcpus: Math.min(2, actor.vcpus),
                    ramGiB: Math.min(4, actor.ramGiB),
                    diskGiB: Math.min(30, actor.diskGiB),
                  }}
                />
                <Text
                  label="VM count"
                  name="count"
                  type="number"
                  defaultValue="2"
                  min="1"
                  max="100"
                />
                <Text
                  label="Maximum lifetime in hours"
                  name="lifetime"
                  type="number"
                  defaultValue="2"
                  min="1"
                  max="168"
                />
                <label>
                  <input type="checkbox" name="power" defaultChecked /> Allow
                  start, stop and reboot
                </label>
                <label>
                  <input type="checkbox" name="clone" /> Allow cloning stopped
                  VMs
                </label>
                <label>
                  <input type="checkbox" name="resize" /> Allow resizing stopped
                  VMs
                </label>
                <label>
                  <input type="checkbox" name="delete" defaultChecked /> Allow
                  deletion
                </label>
              </>
            )}
            <p>This token lasts one year and can manage only VMs it creates.</p>
          </Form>
        );
      case "secret":
        return (
          <div className="fields">
            <p>
              Copy this token now. It can manage your account’s{" "}
              {data.actor ? "" : "simulated "}VMs until revoked.
            </p>
            <div className="command">
              <code>{p.secret}</code>
              <CopyButton text={p.secret} />
            </div>
            <Button onClick={close}>Done</Button>
          </div>
        );
      case "history":
        return (
          <div className="fields">
            <h3>{p.image.name}</h3>
            {[p.image.version, ...(p.image.history || [])].map((v, i) => (
              <div className="spread" key={i}>
                {v}
                {i === 0 ? <Badge>Current</Badge> : <small>Previous</small>}
              </div>
            ))}
          </div>
        );
      case "confirm":
        return (
          <Form
            label={action[0]}
            danger
            submit={() =>
              run(p.op, { id: p.id, name: p.name, enabled: p.enabled })
            }
          >
            <p>
              <strong>{p.label || p.name}</strong>
            </p>
            <p>
              {data.actor && p.op === "tail"
                ? "Remove this account’s enrollment credentials. Delete its VMs first."
                : action[1]}
            </p>
          </Form>
        );
      default:
        return (
          <Form
            label={
              {
                key: "Add key",
                tail: "Connect",
                domain: "Connect domain",
                token: "Create token",
              }[type]
            }
            submit={(f) => run(type, data.actor ? f : { name: f.name })}
          >
            <Text
              label={
                {
                  key: "Key label",
                  tail: "Tailnet name",
                  domain: "Cloudflare domain",
                  token: "Token name",
                }[type]
              }
              name="name"
              placeholder={
                {
                  key: "MacBook Pro",
                  tail: "example.ts.net",
                  domain: "example.com",
                  token: "CI runner",
                }[type]
              }
              defaultValue={type === "tail" ? actor.tail : undefined}
              autoFocus
            />
            {type === "key" && (
              <label className="field">
                {data.actor ? "OpenSSH public key" : "Sample public key"}
                <textarea
                  name="sshPublicKey"
                  required
                  placeholder="ssh-ed25519 …"
                />
              </label>
            )}
            {data.actor && type === "tail" && (
              <>
                <Text
                  label="OAuth client ID"
                  name="clientId"
                  autoComplete="off"
                />
                <Text
                  label="OAuth client secret"
                  name="value"
                  type="password"
                  autoComplete="new-password"
                />
                <Text label="Device tag" name="tag" defaultValue="tag:vman" />
              </>
            )}
            {data.actor && type === "domain" && (
              <Text
                label="Cloudflare API token"
                name="value"
                type="password"
                autoComplete="new-password"
              />
            )}
            <div className="note">
              {data.actor
                ? {
                    tail: "Use a Tailscale OAuth client with auth_keys and devices:core write permissions scoped to the VM tag. Each guest receives a single-use key.",
                    domain:
                      "Grant Zone Read, DNS Edit on this zone and Cloudflare Tunnel Edit on its account.",
                    token:
                      "Keep this token private. It grants access to this account’s VMs.",
                    key: "This public key will be installed on newly created VMs.",
                  }[type]
                : type === "token"
                  ? "This creates an example token for " + actor.name + "."
                  : type === "key"
                    ? "Only the label is stored. Use placeholder data."
                    : "The preview simulates provider authorization. Do not enter credentials."}
            </div>
          </Form>
        );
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
