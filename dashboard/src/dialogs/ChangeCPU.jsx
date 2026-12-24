import React, { useState } from "react";
import { useApp, cpuModes } from "../components/ui";
import { Form } from "./Form";
import { CPUChoice } from "./CPUChoice";

export function ChangeCPU({ vm }) {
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
