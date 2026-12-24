import React, { useState } from "react";
import { Check } from "lucide-react";
import { useApp, OS, Select, resources, total } from "../components/ui";
import { Text, Form, sizes, Sizing } from "./Form";
import { CPUChoice } from "./CPUChoice";
import { DiskOptions } from "./DiskOptions";

export function CreateVM({ image, source }) {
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
