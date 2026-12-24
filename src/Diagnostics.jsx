import React from "react";
import { Activity, Cpu, HardDrive, History, Server } from "lucide-react";
import { Badge, Panel, duration, time, useApp } from "./ui";

const gib = 2 ** 30;
const bytes = (n) => (n / gib).toFixed(1) + " GiB";

function buildLabel(build) {
  if (!build) return "Build details unavailable";
  const hash = build.revision?.slice(0, 12);
  return hash && !build.version.includes(hash)
    ? build.version + " · " + hash
    : build.version;
}

export function DiskAlert({ settings }) {
  const { data, admin, diskBlocked } = useApp();
  if (!diskBlocked && data.diskPressure !== "warning") return null;
  const unknown = data.diskPressure === "unknown";
  const remaining = data.diagnostics?.workingBytes;
  return (
    <div
      role="alert"
      className={"disk-alert " + (diskBlocked ? "error-box" : "note")}
    >
      <HardDrive size={19} />
      <div>
        <strong>
          {unknown
            ? "Free disk space unavailable"
            : diskBlocked
              ? "Critical disk pressure"
              : "Low disk space"}
        </strong>
        {remaining != null && " · " + bytes(remaining) + " after reservations"}
        <div>
          {diskBlocked
            ? "New disks, disk growth and image writes are paused. Existing VMs stay online."
            : "Large disk requests may fail. Free up space before creating more VMs."}
        </div>
      </div>
      {admin && !settings && <a href="#settings/storage">Review storage</a>}
    </div>
  );
}

function StorageUsage({ d, vms }) {
  const disks = vms
    .filter((v) => v.diskBytes > 0)
    .sort((a, b) => b.diskBytes - a.diskBytes);
  const totals = [
    ["VM disks", disks.reduce((n, v) => n + v.diskBytes, 0)],
    ["Catalog cache", d.cacheBytes],
    ["Imports", d.importBytes],
    ["Snapshots", d.snapshotBytes],
  ];
  return (
    <div className="storage-usage">
      <div className="spread">
        <strong>Allocated storage</strong>
        <a className="link" href="#images">
          Manage images
        </a>
      </div>
      <div className="storage-totals">
        {totals.map(([label, amount]) => (
          <div key={label}>
            <small>{label}</small>
            <span>{bytes(amount || 0)}</span>
          </div>
        ))}
      </div>
      {disks.length > 0 && (
        <>
          <small>
            Largest VM disks · Shared blocks may count more than once
          </small>
          {disks.slice(0, 5).map((v) => (
            <a href={"#vm/" + v.id} className="storage-disk" key={v.id}>
              <span>{v.name}</span>
              <div className="meter">
                <i
                  style={{
                    width: (100 * v.diskBytes) / disks[0].diskBytes + "%",
                  }}
                />
              </div>
              <span>{bytes(v.diskBytes)}</span>
            </a>
          ))}
        </>
      )}
    </div>
  );
}

export default function Diagnostics() {
  const { data, now } = useApp();
  const d = data.diagnostics;
  if (!d) return null;
  const { controller, runtime, runtimeHealthy, workingBytes } = d;
  const elapsed = (stamp) => duration(Math.max(0, now - stamp));
  const different =
    runtime?.revision &&
    controller.revision &&
    runtime.revision !== controller.revision;
  const limits = data.diskLimits;
  const failures = data.events.filter(
    (e) =>
      e.time >= now - 86400 &&
      ["Failed", "Resize failed", "Recovery scheduled"].includes(e.kind),
  );
  return (
    <Panel
      title="Server diagnostics"
      className="diagnostics"
      actions={
        <Badge tone={runtimeHealthy ? "ok" : "warn"}>
          {runtimeHealthy ? "Runtime connected" : "Heartbeat overdue"}
        </Badge>
      }
    >
      <div className="diagnostic-grid">
        <div>
          <Activity size={17} />
          <div>
            <strong>Controller</strong>
            <span title={controller.revision}>{buildLabel(controller)}</span>
            <small>Up for {elapsed(controller.started)}</small>
          </div>
        </div>
        <div>
          <Server size={17} />
          <div>
            <strong>VM runtime</strong>
            <span title={runtime?.revision}>{buildLabel(runtime)}</span>
            <small>
              {runtime && "Up for " + elapsed(runtime.started) + " · "}
              {d.lastHeartbeat
                ? "Last reply " + elapsed(d.lastHeartbeat) + " ago"
                : "Waiting for a reply"}
            </small>
            {different && (
              <small className="diag-warning">
                Different revision. Restarting the runtime interrupts VMs.
              </small>
            )}
          </div>
        </div>
        <div>
          <Cpu size={17} />
          <div>
            <strong>Linux host</strong>
            <span>{d.kernel || "Kernel version unavailable"}</span>
            <small>
              {d.hostUptime != null &&
                "Up for " + duration(d.hostUptime) + " · "}
              {data.unavailable || "VM launch checks passed at startup"}
            </small>
          </div>
        </div>
        <div>
          <HardDrive size={17} />
          <div>
            <strong>VM storage</strong>
            <span>
              {workingBytes == null
                ? "Free space unavailable"
                : bytes(workingBytes) + " available after reservations"}
            </span>
            <small>
              {d.storage}
              {d.filesystem && " · " + d.filesystem}
            </small>
            {workingBytes != null && (
              <small>
                {bytes(data.freeBytes)} free · {data.reserve.diskGiB} GiB host
                reserve · {bytes(d.pendingBytes)} pending
              </small>
            )}
            {limits && (
              <small
                className={data.diskPressure !== "normal" ? "diag-warning" : ""}
              >
                Warning below {limits.warningGiB} GiB · Critical at{" "}
                {limits.criticalGiB} GiB
                {workingBytes != null &&
                  " · " +
                    bytes(
                      Math.max(0, workingBytes - limits.criticalGiB * gib),
                    ) +
                    " for new allocations"}
              </small>
            )}
          </div>
        </div>
      </div>
      <StorageUsage d={d} vms={data.vms} />
      <div className="list-row">
        <History size={17} />
        <div>
          <strong>VM failures and recovery · Last 24 hours</strong>
          {failures.length ? (
            failures.slice(0, 5).map((event, i) => (
              <small key={i}>
                {time(event.time)} · {event.subject} · {event.kind}
              </small>
            ))
          ) : (
            <small>No failures or retries recorded</small>
          )}
        </div>
        {failures.length > 0 && (
          <a className="link" href="#activity">
            View activity
          </a>
        )}
      </div>
    </Panel>
  );
}
