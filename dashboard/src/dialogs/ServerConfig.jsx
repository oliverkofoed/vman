import React, { useState } from "react";
import { useApp, Select } from "../components/ui";
import { Text, Form, sizes, Sizing } from "./Form";

export function ServerConfig() {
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
