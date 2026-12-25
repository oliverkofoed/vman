import { dashboard } from "../api";
import React, { useEffect, useState, useMemo, useRef } from "react";
import {
  Cpu,
  MemoryStick,
  HardDrive,
  ArrowDownUp,
  Maximize2,
  RotateCcw,
} from "lucide-react";
import {
  useApp,
  IconButton,
  Segments,
  Overlay,
  Empty,
  hardware,
  resources,
  time,
  total,
} from "../components/ui";
import { ranges, clock, clamp, stackHistory, other } from "./metrics";
import "./overview.css";

const palette = [
  "#099b82",
  "#44bfb4",
  "#478be4",
  "#7b75df",
  "#f0a441",
  "#e67786",
  "#149abe",
  "#92be54",
  "#c973bd",
  "#5264b9",
  "#db8350",
  "#9771cf",
];
const metrics = [
  { title: "CPU", icon: Cpu, unit: "cores" },
  { title: "Memory", icon: MemoryStick, unit: "GiB" },
  { title: "Storage", icon: HardDrive, unit: "GiB" },
  { title: "Network", icon: ArrowDownUp, unit: "Mbps" },
];
function color(vm) {
  if (vm === other) return "#8998ad";
  // Keep the same hue after sorting, account filtering and VM creation.
  const number = Number(vm.id.replace("vm-", ""));
  const i = Number.isFinite(number)
    ? number - 11
    : [...vm.id].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 0);
  return palette[i] ?? "hsl(" + ((i * 137.508) % 360) + " 56% 53%)";
}
const pretty = (n) =>
  Number(n.toFixed(n >= 100 ? 0 : n >= 10 ? 1 : 2)).toLocaleString("en-US");
function axisLimit(peak) {
  const base = Math.pow(10, Math.floor(Math.log10(Math.max(1, peak))));
  return (
    base *
    [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].find((n) => base * n >= peak)
  );
}
function band({ bottom, top }, limit) {
  const point = (i, value) =>
    i + "," + (100 - (100 * value) / limit).toFixed(3);
  const upper = top.map((v, i) => point(i, v)).join(" ");
  const lower = bottom
    .map((v, i) => point(i, v))
    .reverse()
    .join(" ");
  return "M" + upper + "L" + lower + "Z";
}

function OverviewCharts({ machines: active, account }) {
  const { now, events, actor, admin, data } = useApp();
  const scope = account || (!admin ? actor : null);
  const [range, setRange] = useState("24h");
  const [deleted, setDeleted] = useState([]),
    [archiveID, setID] = useState(""),
    [archiveError, setArchiveError] = useState("");
  const step = ranges[range] / 240;
  const recent = events.find(
    (e) => e.kind === "Deleted" || e.kind === "Expired",
  )?.ref;
  const accountID = scope?.id || "";
  useEffect(() => {
    const ctrl = new AbortController();
    setDeleted([]);
    setArchiveError("");
    if (!data.actor) return;
    async function load() {
      let offset = 0;
      const archive = [];
      do {
        const page = await dashboard(
          "history?" +
            new URLSearchParams({ step, account: accountID, offset }),
          null,
          ctrl.signal,
        );
        for (const vm of page.archive || [])
          archive.push({ ...vm, history: page.history[vm.id] || {} });
        offset = page.next;
      } while (offset);
      if (!ctrl.signal.aborted) setDeleted(archive);
    }
    load().catch((e) => {
      if (!ctrl.signal.aborted) setArchiveError(e.message);
    });
    return () => ctrl.abort();
  }, [data.actor, accountID, step, recent]);
  const archive = (data.actor ? deleted : data.archive || []).filter(
    (v) =>
      (!accountID || v.account === accountID) &&
      v.deleted > now - ranges[range],
  );
  const selected = archive.find((v) => v.id === archiveID);
  const machines = selected ? [selected] : [...active, ...archive];
  const [view, setView] = useState("Whole host");
  const host =
    !scope && !selected && (data.actor ? data.hostHistory?.[step] : "preview");
  const includeHost = host && view === "Whole host";
  const legend = includeHost ? [other, ...machines] : machines;
  const [zoom, setZoom] = useState(null);
  const [expanded, expand] = useState(false);
  const [cursor, setCursor] = useState(null);
  const [pin, setPin] = useState(null);
  const [highlight, setHighlight] = useState(null);
  const drag = useRef(null);
  const [start, setStart] = useState(null);
  // Keep every track on the same samples, including the endpoints of a zoomed interval.
  const anchor = zoom?.anchor ?? now;
  const { times, rows } = useMemo(() => {
    const { times, rows } = stackHistory(
      machines,
      anchor,
      range,
      events,
      zoom?.window,
      host,
      includeHost,
    );
    rows.forEach((row, i) => {
      if (i < resources.length) {
        row.capacity = scope
          ? scope[resources[i]]
          : (row.capacity ?? (data.hardware || hardware)[i]);
      }
      row.limit =
        !selected && row.capacity > 0
          ? row.capacity
          : axisLimit(Math.max(...row.total));
      row.layers.forEach((layer) => {
        layer.path = band(layer, row.limit);
      });
    });
    return { times, rows };
  }, [
    machines,
    events,
    range,
    anchor,
    zoom,
    includeHost,
    host,
    data.hardware,
    scope,
    selected,
  ]);
  const end = times.length - 1;
  const index = cursor?.index ?? end;
  const focus = legend.find((m) => m.id === (pin || highlight || cursor?.id));
  const names = new Set(),
    duplicateNames = new Set();
  for (const v of machines) {
    if (names.has(v.name)) duplicateNames.add(v.name);
    names.add(v.name);
  }
  const label = (v) =>
    (duplicateNames.has(v.name) ? v.name + " · " + v.id : v.name) +
    (v.deleted ? " · " + v.reason : "");
  const stamps = events.filter(
    (e) =>
      ["Started", "Stopped", "Rebooted", "Created"].includes(e.kind) &&
      e.time > times[0] &&
      e.time <= times[end] &&
      machines.some((vm) => vm.id === e.ref),
  );
  const scale = times[end] - times[0];
  const detailedTicks = scale > 86400 && scale < 604800;
  const formatTick = (t) =>
    scale < 600
      ? new Date(t * 1000).toLocaleTimeString("en-GB")
      : detailedTicks
        ? new Date(t * 1000).toLocaleString("en-GB", {
            day: "2-digit",
            month: "2-digit",
            hour: "2-digit",
            minute: "2-digit",
          })
        : clock(t, scale <= 86400 ? "1h" : "7d");
  const readIndex = (e) => {
    const rect = e.currentTarget.getBoundingClientRect();
    return clamp(
      Math.round(((e.clientX - rect.left) * end) / (rect.width || 1)),
      0,
      end,
    );
  };
  function reset() {
    setCursor(null);
    setZoom(null);
    setStart(null);
    drag.current = null;
  }
  function finish(e) {
    if (drag.current === null) return;
    const from = drag.current,
      to = readIndex(e);
    if (Math.abs(to - from) >= 6) {
      const offset = zoom?.window[0] ?? 0;
      setZoom({
        anchor,
        window: [Math.min(from, to) + offset, Math.max(from, to) + offset],
      });
      setCursor(null);
    }
    setStart(null);
    drag.current = null;
  }
  function scrub(e, i) {
    setCursor({ index: readIndex(e), id: e.target.dataset.series, track: i });
  }
  function key(e, i) {
    if (e.key === "Escape") {
      setPin(null);
      setCursor(null);
      return;
    }
    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) return;
    e.preventDefault();
    const next =
      e.key === "Home"
        ? 0
        : e.key === "End"
          ? end
          : index + (e.key === "ArrowRight" ? 1 : -1);
    setCursor({ index: clamp(next, 0, end), track: i });
  }
  const body = (
    <div className="history">
      <div className="history-tools">
        <h2>Resource usage</h2>
        {host && (
          <Segments
            label="Resource scope"
            values={["Whole host", "VMs only"]}
            value={view}
            onChange={(v) => {
              setView(v);
              setPin(null);
              setHighlight(null);
            }}
          />
        )}
        <div className="actions">
          {zoom && (
            <IconButton label="Reset zoom" icon={RotateCcw} onClick={reset} />
          )}
          <Segments
            label="Chart range"
            values={Object.keys(ranges)}
            value={range}
            onChange={(value) => {
              reset();
              setRange(value);
            }}
          />
          {!expanded && (
            <IconButton
              label="Expand chart"
              icon={Maximize2}
              onClick={() => expand(true)}
            />
          )}
        </div>
      </div>
      {archiveError && (
        <div className="error-box">History unavailable · {archiveError}</div>
      )}
      {!!archive.length && (
        <div className="archive-bar">
          <label>
            History{" "}
            <select
              value={selected?.id || ""}
              onChange={(e) => {
                reset();
                setID(e.target.value);
              }}
            >
              <option value="">
                {includeHost ? "Whole host" : "All VMs"} · {archive.length}{" "}
                archived
              </option>
              {archive.map((vm) => (
                <option key={vm.id} value={vm.id}>
                  {vm.name} · {vm.id} · {vm.reason}
                </option>
              ))}
            </select>
          </label>
          {selected && (
            <small>
              {selected.reason}{" "}
              {new Date(selected.deleted * 1000).toLocaleString()} ·{" "}
              {selected.vcpus} vCPU · {selected.ramGiB} GiB RAM ·{" "}
              {selected.diskGiB} GiB disk
            </small>
          )}
        </div>
      )}
      {selected && (
        <details className="archive-bar">
          <summary>{selected.name} · Allocation history</summary>
          {(
            selected.allocations || [{ at: selected.created, ...selected }]
          ).map((a, i) => (
            <div key={i}>
              {new Date(a.at * 1000).toLocaleString()} · {a.vcpus} vCPU ·{" "}
              {a.ramGiB} GiB RAM · {a.diskGiB} GiB disk
            </div>
          ))}
        </details>
      )}
      {!legend.length ? (
        <Empty>No VMs to chart yet.</Empty>
      ) : (
        <>
          <div
            className="machine-key"
            role="group"
            aria-label="Highlight a series across charts"
            onMouseLeave={() => setHighlight(null)}
          >
            {legend.map((vm) => (
              <button
                type="button"
                key={vm.id}
                title={
                  vm === other
                    ? "Host usage outside VM processes and disks · Click to pin"
                    : label(vm) + " · Click to pin"
                }
                aria-label={"Highlight " + label(vm)}
                aria-pressed={pin === vm.id}
                onMouseEnter={() => setHighlight(vm.id)}
                onMouseLeave={() => setHighlight(null)}
                onClick={() => {
                  setPin(pin === vm.id ? null : vm.id);
                  setHighlight(null);
                }}
                className={focus && vm !== focus ? "dim" : ""}
              >
                <i style={{ background: color(vm) }} />
                <span>{label(vm)}</span>
              </button>
            ))}
          </div>
          {includeHost && (
            <small className="host-note">
              Other is host usage outside Firecracker processes and VM disks.
              Storage covers the filesystem holding the VMs.
            </small>
          )}
          {metrics.map(({ title, icon: Icon, unit }, i) => {
            const { layers, total: totals, limit, capacity: cap } = rows[i];
            const activeFocus = i === 3 && focus === other ? null : focus;
            const current = layers.find((l) => l.vm === activeFocus);
            const missingHost =
              includeHost && i < 3 && layers[0].values[index] == null;
            const value = current
              ? current.values[index]
              : missingHost && !machines.length
                ? null
                : totals[index];
            const allocated =
              i < 3
                ? total(
                    machines.filter((m) => !m.deleted),
                    resources[i],
                  )
                : null;
            const scaleUnit = unit === "GiB" && limit >= 1024 ? 1024 : 1;
            const unitText = scaleUnit === 1024 ? "TiB" : unit;
            const currentUnit =
              scaleUnit === 1024 && value != null && value < 1024
                ? "GiB"
                : unitText;
            return (
              <div key={title} className="history-row">
                <div className="history-info">
                  <h3>
                    <Icon size={16} />
                    {title}
                  </h3>
                  <div className="history-number">
                    {value == null
                      ? "—"
                      : pretty(value / (currentUnit === "TiB" ? 1024 : 1))}{" "}
                    <small>{currentUnit}</small>
                  </div>
                  <small
                    title={
                      activeFocus
                        ? label(activeFocus)
                        : i < 3
                          ? allocated +
                            " " +
                            (i === 0 ? "vCPUs" : "GiB") +
                            " allocated"
                          : undefined
                    }
                  >
                    {activeFocus ? (
                      <>
                        <i style={{ background: color(activeFocus) }} />
                        {label(activeFocus)}
                      </>
                    ) : missingHost ? (
                      machines.length ? (
                        "VMs only · No host sample"
                      ) : (
                        "No host sample"
                      )
                    ) : i === 3 ? (
                      includeHost ? (
                        "VM traffic · In + out"
                      ) : (
                        "In + out"
                      )
                    ) : i === 0 ? (
                      cap + (scope ? " vCPUs" : " logical CPUs")
                    ) : (
                      pretty(cap / scaleUnit) + " " + unitText + " capacity"
                    )}
                  </small>
                </div>
                <div
                  className="history-plot"
                  role="img"
                  tabIndex={0}
                  aria-label={title + " over " + range}
                  aria-description="Use the left and right arrow keys to inspect time. Drag to zoom."
                  onKeyDown={(e) => key(e, i)}
                  onBlur={() => setCursor(null)}
                  onPointerMove={(e) => scrub(e, i)}
                  onPointerLeave={(e) => {
                    if (drag.current === null && e.pointerType !== "touch")
                      setCursor(null);
                  }}
                  onPointerDown={(e) => {
                    if (e.button !== 0) return;
                    drag.current = readIndex(e);
                    setStart(drag.current);
                    scrub(e, i);
                    e.currentTarget.setPointerCapture?.(e.pointerId);
                  }}
                  onPointerUp={finish}
                  onPointerCancel={() => {
                    drag.current = null;
                    setStart(null);
                    setCursor(null);
                  }}
                >
                  {[0, 1, 2].map((n) => (
                    <div
                      key={n}
                      className="history-scale"
                      style={{ top: n * 50 + "%" }}
                    >
                      <span>
                        {pretty(((1 - n / 2) * limit) / scaleUnit)}
                        {n === 0 && currentUnit !== unitText
                          ? " " + unitText
                          : ""}
                      </span>
                    </div>
                  ))}
                  <svg
                    viewBox={"0 0 " + end + " 100"}
                    preserveAspectRatio="none"
                    aria-hidden="true"
                  >
                    {layers.map((layer) => (
                      <path
                        key={layer.vm.id}
                        data-vm={layer.vm === other ? undefined : layer.vm.id}
                        data-series={layer.vm.id}
                        d={layer.path}
                        fill={color(layer.vm)}
                        stroke="var(--surface)"
                        vectorEffect="non-scaling-stroke"
                        strokeWidth=".55"
                        opacity={
                          !activeFocus ? 0.88 : layer === current ? 1 : 0.23
                        }
                      />
                    ))}
                  </svg>
                  {cursor && (
                    <>
                      <div
                        className="history-cursor"
                        style={{ left: (index / end) * 100 + "%" }}
                      />
                      {start !== null && (
                        <div
                          className="selection"
                          style={{
                            left: (Math.min(start, index) / end) * 100 + "%",
                            width: (Math.abs(start - index) / end) * 100 + "%",
                          }}
                        />
                      )}
                      {cursor.track === i && (
                        <span
                          className="history-stamp"
                          style={{
                            left:
                              "clamp(0%, calc(" +
                              (index / end) * 100 +
                              "% - 61px), 100% - 122px)",
                          }}
                        >
                          {scale < 600
                            ? formatTick(times[index])
                            : time(times[index])}
                        </span>
                      )}
                    </>
                  )}
                  {i === 3 && (
                    <>
                      {stamps.slice(0, 20).map((e, j) => (
                        <span
                          className="event-mark"
                          key={j}
                          title={
                            e.subject + " · " + e.kind + " · " + time(e.time)
                          }
                          style={{
                            left: (100 * (e.time - times[0])) / scale + "%",
                          }}
                        />
                      ))}
                      <div
                        className={
                          detailedTicks
                            ? "history-time detailed"
                            : "history-time"
                        }
                      >
                        {Array.from({ length: 7 }, (_, j) => (
                          <span key={j} style={{ left: (j / 6) * 100 + "%" }}>
                            {j === 6 && !zoom
                              ? "Now"
                              : formatTick(times[0] + (j * scale) / 6)}
                          </span>
                        ))}
                      </div>
                    </>
                  )}
                </div>
              </div>
            );
          })}
        </>
      )}
    </div>
  );
  return expanded ? (
    <Overlay
      title="Performance history"
      wide
      close={() => {
        expand(false);
        setCursor(null);
      }}
    >
      {body}
    </Overlay>
  ) : (
    <section aria-label="VM resource history" className="panel">
      {body}
    </section>
  );
}
export default OverviewCharts;
