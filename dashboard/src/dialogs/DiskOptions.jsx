import React from "react";
import { Select } from "../components/ui";

export function DiskOptions({ policy, set, locked, amount, copy }) {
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
