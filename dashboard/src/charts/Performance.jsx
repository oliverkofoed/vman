import React, { useState, useId, useMemo, useRef } from "react";
import {
  Cpu,
  MemoryStick,
  HardDrive,
  ArrowDownUp,
  Maximize2,
  ChevronDown,
  Check,
  RotateCcw,
} from "lucide-react";
import {
  useApp,
  IconButton,
  Segments,
  time,
  resources,
  hardware,
  Menu,
  Item,
  Overlay,
  space,
  total,
} from "../components/ui";
import { ranges, clock, clamp, series } from "./metrics";

const colors = [
  "var(--green)",
  "var(--purple)",
  "var(--blue)",
  "var(--orange)",
];
const names = ["CPU usage", "Memory", "Storage", "Network"];
const channels = [
  [
    [0, "CPU", 0],
    [1, "Memory", 1],
  ],
  [[2, "Storage", 2]],
  [
    [5, "Read", 2],
    [6, "Write", 1],
  ],
  [
    [3, "Inbound", 3],
    [4, "Outbound", 2],
  ],
];
const modes = ["CPU & memory", "Disk space", "Disk I/O", "Network"];

function path(values, w, h, top = 100) {
  return values
    .map(
      (v, i) =>
        (i ? "L" : "M") +
        ((i / (values.length - 1)) * w).toFixed(2) +
        " " +
        (h - clamp(v / top, 0, 1) * h).toFixed(2),
    )
    .join("");
}
function Trace({ values, color, top = 100, small = false, opacity = 1 }) {
  const id = "fill" + useId().replace(/[^a-zA-Z0-9]/g, "");
  const d = path(values, 1000, 200, top);
  return (
    <g opacity={opacity}>
      <defs>
        <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
          <stop stopColor={color} stopOpacity={small ? 0.24 : 0.19} />
          <stop
            offset="100%"
            stopColor={color}
            stopOpacity={small ? 0.015 : 0.012}
          />
        </linearGradient>
      </defs>
      <path d={d + "L1000 200H0Z"} fill={"url(#" + id + ")"} />
      <path
        d={d}
        stroke={color}
        fill="none"
        strokeWidth={small ? 1.5 : 2}
        vectorEffect="non-scaling-stroke"
        strokeLinejoin="round"
        strokeLinecap="round"
      />
    </g>
  );
}

export function Spark({ values, color = colors[0] }) {
  return (
    <svg
      aria-hidden
      className="spark"
      viewBox="0 0 1000 200"
      preserveAspectRatio="none"
    >
      <Trace values={values} color={color} small />
    </svg>
  );
}
const last = (arr) => arr[arr.length - 1];
const round = (n) => +n.toFixed(1);

export default function Performance({ vm, account }) {
  const { data, vms, now, admin, actor } = useApp();
  const [range, setRange] = useState("24h"),
    [mode, setMode] = useState(0),
    [expanded, expand] = useState(false),
    [hover, point] = useState(null),
    [zoom, setZoom] = useState(null),
    [hide, setHide] = useState(-1);
  const drag = useRef(null);
  const who = account || (!admin ? actor : null);
  const list = vm ? [vm] : vms.filter((v) => !who || v.account === who.id);
  const caps = resources.map((k, i) =>
    vm ? vm[k] : who ? who[k] : (data.hardware || hardware)[i],
  );
  const used = resources.map((k) => (vm ? vm[k] : total(list, k)));
  const usage = caps.map((cap, i) => (100 * used[i]) / cap);
  const scope = vm?.id || who?.id || data.host;
  const metrics = useMemo(
    () => series(now, range, scope, usage, list, vm, data.events),
    [now, range, scope, data, vm],
  );
  const visible = zoom ? metrics.slice(zoom[0], zoom[1] + 1) : metrics;
  const curr = visible[hover] || last(visible);
  const events = data.events.filter(
    (e) =>
      list.some((v) => v.id === e.ref) &&
      ["Started", "Stopped", "Rebooted", "Created"].includes(e.kind) &&
      e.time > visible[0].t &&
      e.time <= last(visible).t,
  );
  const at = (x) =>
    (100 * (x - visible[0].t)) / (last(visible).t - visible[0].t);
  const index = (e) => {
    const box = e.currentTarget.getBoundingClientRect();
    return clamp(
      Math.round(((e.clientX - box.left) / box.width) * (visible.length - 1)),
      0,
      visible.length - 1,
    );
  };
  function switchMode(i) {
    setMode(i);
    setHide(-1);
  }
  function plot(mode, stacked) {
    const max =
      mode < 2
        ? 100
        : Math.max(
            40,
            Math.ceil(
              Math.max(
                ...visible.map((p) => p.v[mode === 2 ? 5 : 3]),
                ...visible.map((p) => p.v[mode === 2 ? 6 : 4]),
              ) / 40,
            ) * 40,
          );
    const lines = channels[mode];
    const unit = ["%", "%", " MB/s", " Mbps"][mode];

    const hidden = stacked ? -1 : hide;
    return (
      <div key={mode} className={stacked ? "stacked" : ""}>
        {stacked && (
          <div className="legend">
            <strong>{modes[mode]}</strong>
            {lines.map(([k, label, c]) => (
              <span key={k} className="flex">
                <i style={{ background: colors[c] }} />
                {label} {round(curr.v[k])}
                {unit}
              </span>
            ))}
          </div>
        )}
        <div
          className={"plot " + (mode >= 2 ? "units" : "")}
          role="img"
          aria-label={modes[mode] + " over " + range}
        >
          {[0, 1, 2, 3, 4].map((i) => (
            <div key={i} style={{ top: i * 25 + "%" }} className="gridline">
              <span>
                {((4 - i) * max) / 4}
                {unit}
              </span>
            </div>
          ))}
          <svg
            viewBox="0 0 1000 200"
            preserveAspectRatio="none"
            className="chart-svg"
          >
            {lines
              .slice()
              .reverse()
              .map(([k, , c]) => (
                <Trace
                  key={k}
                  color={colors[c]}
                  top={max}
                  values={visible.map((p) => p.v[k])}
                  opacity={k === hidden ? 0 : 1}
                />
              ))}
          </svg>
          <div className="time-axis">
            {Array.from({ length: 7 }, (_, i) => (
              <span key={i}>
                {i === 6 && !zoom
                  ? "Now"
                  : clock(
                      visible[Math.round((i * (visible.length - 1)) / 6)].t,
                      zoom ? "1h" : range,
                    )}
              </span>
            ))}
          </div>
          <div
            className="scrub"
            onPointerLeave={() => {
              if (drag.current === null) point(null);
            }}
            onPointerMove={(e) => point(index(e))}
            onPointerDown={(e) => {
              drag.current = index(e);
              point(index(e));
              e.currentTarget.setPointerCapture?.(e.pointerId);
            }}
            onPointerCancel={() => {
              drag.current = null;
              point(null);
            }}
            onPointerUp={(e) => {
              const end = index(e);
              if (drag.current !== null && Math.abs(end - drag.current) > 8) {
                setZoom([
                  Math.min(end, drag.current) + (zoom?.[0] || 0),
                  Math.max(end, drag.current) + (zoom?.[0] || 0),
                ]);
                point(null);
              }
              drag.current = null;
            }}
          >
            {hover !== null && (
              <>
                <div className="crosshair" style={{ left: at(curr.t) + "%" }}>
                  {lines.map(
                    ([k, , c]) =>
                      k !== hidden && (
                        <i
                          key={k}
                          style={{
                            top: (1 - curr.v[k] / max) * 100 + "%",
                            background: colors[c],
                          }}
                        />
                      ),
                  )}
                </div>
                {drag.current !== null && visible[drag.current] && (
                  <div
                    className="selection"
                    style={{
                      left:
                        Math.min(at(curr.t), at(visible[drag.current].t)) + "%",
                      width:
                        Math.abs(at(curr.t) - at(visible[drag.current].t)) +
                        "%",
                    }}
                  />
                )}
                {!stacked && (
                  <div
                    className="tip"
                    style={{
                      left:
                        "clamp(0px, calc(" +
                        at(curr.t) +
                        "% " +
                        (at(curr.t) > 52 ? "- 185px" : "+ 14px") +
                        "), 100% - 170px)",
                    }}
                  >
                    <small>{time(curr.t)}</small>
                    {lines.map(([k, label, c]) => (
                      <div key={k}>
                        <i style={{ background: colors[c] }} />
                        {label}
                        <b>
                          {round(curr.v[k])}
                          {unit}
                        </b>
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}
          </div>
          {events.slice(0, 12).map((e, i) => (
            <span
              key={i}
              className="event-mark"
              title={e.subject + " · " + e.kind + " · " + time(e.time)}
              style={{ left: at(e.time) + "%" }}
            />
          ))}
        </div>
      </div>
    );
  }
  const lines = channels[mode];
  const graph = (
    <div className="chart-body">
      <div className="chart-head">
        {expanded ? (
          <small>Drag across a chart to zoom all four timelines.</small>
        ) : (
          <div className="flex">
            <Menu
              align="left"
              label="Select chart"
              trigger={
                <span className="flex chart-label">
                  {mode === 0 ? "Resource usage" : modes[mode]}{" "}
                  <ChevronDown size={16} />
                </span>
              }
            >
              {modes.map((m, i) => (
                <Item key={m} onClick={() => switchMode(i)}>
                  {m}
                  {i === mode && <Check size={15} />}
                </Item>
              ))}
            </Menu>
            <div className="legend">
              {lines.map(([k, label, c]) => (
                <button
                  type="button"
                  key={k}
                  disabled={lines.length === 1}
                  style={{ opacity: hide === k ? 0.4 : 1 }}
                  onClick={() => setHide(k === hide ? -1 : k)}
                >
                  <i style={{ background: colors[c] }} />
                  {label}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="actions">
          {zoom && (
            <IconButton
              label="Reset zoom"
              icon={RotateCcw}
              onClick={() => setZoom(null)}
            />
          )}
          <Segments
            label="Chart range"
            values={Object.keys(ranges)}
            value={range}
            onChange={(v) => {
              setRange(v);
              setZoom(null);
              point(null);
            }}
          />
          {!expanded && (
            <IconButton
              icon={Maximize2}
              label="Expand chart"
              onClick={() => expand(true)}
            />
          )}
        </div>
      </div>
      {expanded ? [0, 1, 2, 3].map((i) => plot(i, true)) : plot(mode, false)}
    </div>
  );
  return (
    <>
      <div className="stats">
        {names.map((name, i) => {
          const Icon = [Cpu, MemoryStick, HardDrive, ArrowDownUp][i];
          const actual = round((curr.v[i] * caps[i]) / 100);
          const recent = visible.slice(-36).map((p) => p.v[i]);
          const smallest = Math.min(...recent),
            biggest = Math.max(...recent);
          const spark = recent.map((v) =>
            biggest === 0
              ? 0
              : 14 +
                (70 * (v - smallest)) / Math.max(0.00001, biggest - smallest),
          );
          const value =
            i === 0
              ? round(curr.v[0])
              : i === 2
                ? round(actual / (caps[2] >= 1024 ? 1024 : 1))
                : i === 1
                  ? actual
                  : round(curr.v[3] + curr.v[4]);
          const label =
            i === 0
              ? "%"
              : i === 1
                ? "GiB"
                : i === 2
                  ? caps[2] >= 1024
                    ? "TiB"
                    : "GiB"
                  : "Mbps";
          return (
            <button
              key={i}
              type="button"
              className="stat panel"
              onClick={() => {
                switchMode([0, 0, 1, 3][i]);
                setHide(i < 2 ? 1 - i : -1);
              }}
              style={{ "--accent": colors[i] }}
            >
              <span className="stat-name">
                <Icon size={16} />
                {name}
              </span>
              <span className="stat-value">
                {value}
                <span>{label}</span>
              </span>
              <span className="stat-detail">
                {i === 0
                  ? actual +
                    " of " +
                    caps[0] +
                    (who || vm ? " vCPUs" : " logical CPUs")
                  : i === 1
                    ? round(curr.v[i]) + "% of " + caps[1] + " GiB"
                    : i === 2
                      ? round(curr.v[i]) + "% of " + space(caps[2])
                      : "↓ " + round(curr.v[3]) + "  ↑ " + round(curr.v[4])}
              </span>
              <Spark color={colors[i]} values={spark} />
            </button>
          );
        })}
      </div>
      <section className="panel graph">{!expanded && graph}</section>
      {expanded && (
        <Overlay wide title="Performance history" close={() => expand(false)}>
          {graph}
        </Overlay>
      )}
    </>
  );
}
