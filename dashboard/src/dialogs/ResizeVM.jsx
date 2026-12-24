import React, { useState } from "react";
import { useApp, total } from "../components/ui";
import { Form, sizes, Sizing } from "./Form";
import { CPUChoice } from "./CPUChoice";
import { DiskOptions } from "./DiskOptions";

export function ResizeVM({ vm }) {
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
