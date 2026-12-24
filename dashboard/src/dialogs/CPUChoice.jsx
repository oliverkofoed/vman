import React from "react";
import { useApp, Segments, cpuModes, cpuLabels } from "../components/ui";

export function CPUChoice({ account, mode, set }) {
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
