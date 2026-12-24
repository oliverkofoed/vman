import React, { useState } from "react";
import { CloudDownload } from "lucide-react";
import { useApp, Button, OS, Select, Segments, Badge } from "../components/ui";
import { Text, Form } from "./Form";

export function AddImage({ vm }) {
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
