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
} from "./ui";
const confirmations = {
  "revoke-agent": [
    "Revoke agent access",
    "API access ends immediately. Existing VMs keep their expiry. Revocation does not remove SSH keys from guests.",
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
  "remove-key": ["Remove SSH key", "New VMs will no longer receive this key."],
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
    if (busy) return;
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
function Sizing({ initial, host = false, policy, set }) {
  return (
    <div className={policy ? "policy" : "sizing"}>
      {resources.map((k, i) => (
        <div key={k}>
          <Text
            label={units[i]}
            name={k}
            type="number"
            min={host ? 0 : i === 2 && !policy ? 4 : 1}
            max={policy ? hardware[i] * 4 : hardware[i]}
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
function Create({ image }) {
  const { images, actor, run, vms } = useApp();
  const [choice, choose] = useState(image || images[0]),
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
      label="Create VM"
      submit={async (f) => {
        const v = await run(
          "create",
          { name: f.name, image: choice.id, ...sizes(f), ttl },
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
        pattern="[a-z0-9][a-z0-9\-]*"
        maxLength={63}
      />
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
      <div>
        <Sizing initial={{ vcpus: 2, ramGiB: 4, diskGiB: 30 }} />
        <small className="help">
          Remaining quota · {remaining[0]} vCPUs · {remaining[1]} GiB RAM ·{" "}
          {remaining[2]} GiB disk
        </small>
      </div>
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
      <div className="note flex">
        <OS os="Tailscale" size={18} />
        {actor.tail ? "Auto-join " + actor.tail : "No tailnet connected"} ·{" "}
        {actor.keys?.length || 0} SSH keys
      </div>
    </Form>
  );
}
function AddImage({ vm }) {
  const { vms, actor, admin, images, run } = useApp();
  const own = vms.filter((v) => v.account === actor.id);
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
          disabled={mode === "From VM" && !id}
          submit={(f) =>
            run(mode === "Import" ? "import" : "snapshot", {
              name: f.name,
              id,
              public: visibility === "Server-wide",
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
              {!own.length && <small>Create a VM first.</small>}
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
                  accept=".ext4,.img,.gz,.zst"
                />
              )}
            </>
          )}
          <Text label="Image name" name="name" placeholder="e.g. devbox-v2" />
          {admin && (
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
            Preview only. VMAN adds a simulated image to the catalog. No files
            are transferred or disks copied.
          </div>
        </Form>
      )}
    </>
  );
}
function RouteForm({ route, vm }) {
  const { actor, vms, run, open } = useApp();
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
        Publishing is simulated.
      </div>
    </Form>
  );
}
function Person({ account }) {
  const { run } = useApp();
  const [reserve, set] = useState(account?.reserved || [false, false, false]);
  return (
    <Form
      label={account ? "Save changes" : "Create invitation"}
      submit={(f) =>
        run("account", {
          person: {
            id: account?.id || "",
            name: f.name,
            email: f.email,
            reserved: reserve,
            ...sizes(f),
          },
        })
      }
    >
      <Text label="Name" name="name" defaultValue={account?.name} />
      <Text
        label="Tailscale identity"
        name="email"
        type="email"
        placeholder="name@example.com"
        defaultValue={account?.email}
      />
      <Sizing
        policy={reserve}
        set={set}
        initial={account || { vcpus: 8, ramGiB: 16, diskGiB: 100 }}
      />
      <div className="note">
        Reserved capacity is guaranteed. Shared resources depend on pool
        availability.
        {!account && " This demo creates an account without sending email."}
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
        run("host", { ...sizes(f), name: f.name, factor: +factor })
      }
    >
      <Text label="Server name" name="name" defaultValue={data.host} />
      <div className="field">
        Reserve for host
        <Sizing initial={data.reserve} host />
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
  const { vms, images, pages, close, open } = useApp();
  const [q, set] = useState("");
  const results = [
    ...pages.map((p) => ({ name: p.title, to: p.id, type: "Page" })),
    ...vms.map((v) => ({
      name: v.name,
      to: "vm/" + v.id,
      type: "VM",
      ip: v.ip,
    })),
    ...images.map((i) => ({ name: i.name, image: i, type: "Launch image" })),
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
  const { run, close, actor } = useApp();
  const titles = {
    create: "Create VM",
    "add-image": "Add image",
    route: p.route ? "Edit route" : "Publish route",
    domain: "Connect domain",
    account: p.account ? "Edit account" : "Invite user",
    host: "Configure server",
    key: "Add SSH key",
    tail: "Connect Tailscale",
    agent: "New agent token",
    token: "Create API token",
    secret: "Your preview token",
    history: "Version history",
    search: "Search VMAN",
  };
  const action = confirmations[p.op];
  const title = type === "confirm" ? action[0] : titles[type];
  function content() {
    switch (type) {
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
            submit={async ({ name }) => {
              const result = await run("agent", { name });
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
            <p>This token lasts one year and can manage only VMs it creates.</p>
          </Form>
        );
      case "secret":
        return (
          <div className="fields">
            <p>
              Copy this preview token now. It can manage your account’s
              simulated VMs until revoked.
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
            submit={() => run(p.op, { id: p.id, name: p.name })}
          >
            <p>
              <strong>{p.label || p.name}</strong>
            </p>
            <p>{action[1]}</p>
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
            submit={(f) => run(type, { name: f.name })}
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
                Sample public key
                <textarea required placeholder="ssh-ed25519 …" />
              </label>
            )}
            <div className="note">
              {type === "token"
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
    <Overlay title={title} close={close}>
      {content()}
    </Overlay>
  );
}
