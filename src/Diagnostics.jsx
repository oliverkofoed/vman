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
  const low = workingBytes != null && workingBytes < 4 * gib;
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
            {low && (
              <small className="diag-warning">
                Less than 4 GiB available for a new guaranteed disk.
              </small>
            )}
          </div>
        </div>
      </div>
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
