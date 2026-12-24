import React, {
  createContext,
  useContext,
  useState,
  useRef,
  useEffect,
} from "react";
import { Check, Copy, Box, ChevronDown, X, Search } from "lucide-react";
import {
  siDebian,
  siUbuntu,
  siAlpinelinux,
  siFedora,
  siCloudflare,
  siTailscale,
} from "simple-icons";
export const AppContext = createContext(null);
export const useApp = () => useContext(AppContext);
export const cx = (...a) => a.filter(Boolean).join(" ");
export const resources = ["vcpus", "ramGiB", "diskGiB"];
export const units = ["vCPUs", "GiB RAM", "GiB disk"];
export const cpuLabels = {
  shared: "Shared",
  reserved: "Reserved",
  dedicated: "Dedicated",
};
export const isOwner = (account) => ["owner", "oliver"].includes(account?.id);

export function roleLabel(account) {
  if (isOwner(account)) return "Server owner";
  return account.role === "admin" ? "Server admin" : "Member";
}

export function cpuModes(account) {
  const max = isOwner(account)
    ? "dedicated"
    : account.maxCpuMode || (account.reserved[0] ? "reserved" : "shared");
  const modes = Object.keys(cpuLabels);
  return modes.slice(0, modes.indexOf(max) + 1);
}
export const hardware = [64, 512, 8192];
export const total = (vms, k) =>
  vms.reduce((n, v) => n + (v.started || k === "diskGiB" ? v[k] : 0), 0);

export function duration(sec) {
  if (sec < 60) return Math.max(0, Math.floor(sec)) + "s";
  if (sec < 3600) return Math.floor(sec / 60) + "m";
  if (sec < 86400)
    return Math.floor(sec / 3600) + "h " + Math.floor((sec % 3600) / 60) + "m";
  return (
    Math.floor(sec / 86400) + "d " + Math.floor((sec % 86400) / 3600) + "h"
  );
}

export function time(t) {
  return new Date(t * 1000).toLocaleString("en-GB", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}
export const space = (g) =>
  g >= 1024 ? +(g / 1024).toFixed(2) + " TiB" : g + " GiB";

export function OS({ os, size = 21 }) {
  const item = {
    Ubuntu: siUbuntu,
    Debian: siDebian,
    Alpine: siAlpinelinux,
    Fedora: siFedora,
    Cloudflare: siCloudflare,
    Tailscale: siTailscale,
  }[os];
  return item ? (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill={os === "Tailscale" ? "currentColor" : "#" + item.hex}
      aria-label={os}
    >
      <path d={item.path} />
    </svg>
  ) : (
    <Box size={size} />
  );
}

export function Avatar({ name }) {
  return (
    <span className="avatar">
      {name
        .split(" ")
        .map((n) => n[0])
        .slice(0, 2)
        .join("")}
    </span>
  );
}

export function Button({ icon: Icon, children, variant, className, ...props }) {
  return (
    <button type="button" className={cx("btn", variant, className)} {...props}>
      {Icon && <Icon size={16} />}
      {children}
    </button>
  );
}

export function IconButton({ icon: Icon, label, ...props }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className="icon-btn"
      {...props}
    >
      <Icon size={17} />
    </button>
  );
}

export function Badge({ children, tone = "ok", dot = true }) {
  return (
    <span className={"badge " + tone}>
      {dot && <i />}
      {children}
    </span>
  );
}

export function CopyButton({ text }) {
  const [done, set] = useState(false),
    { notify } = useApp();
  return (
    <IconButton
      icon={done ? Check : Copy}
      label="Copy"
      onClick={async (e) => {
        e.stopPropagation();
        try {
          await navigator.clipboard.writeText(text);
          set(true);
          setTimeout(() => set(false), 1300);
        } catch {
          notify("Copy unavailable. Select the text to copy it.", true);
        }
      }}
    />
  );
}

export function SearchBox({ value, set, placeholder = "Search", ...props }) {
  return (
    <label className="search">
      <Search size={16} />
      <input
        aria-label={placeholder}
        placeholder={placeholder}
        value={value}
        onChange={(e) => set(e.target.value)}
        {...props}
      />
      {value && (
        <IconButton label="Clear search" icon={X} onClick={() => set("")} />
      )}
    </label>
  );
}

export function Select({ value, onChange, children, label, ...props }) {
  return (
    <div className="select">
      <select
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        {...props}
      >
        {children}
      </select>
      <ChevronDown size={14} />
    </div>
  );
}

export function Segments({ values, value, onChange, label }) {
  return (
    <div className="segments" role="group" aria-label={label}>
      {values.map((v) => (
        <button
          type="button"
          key={v}
          aria-pressed={value === v}
          onClick={() => onChange(v)}
        >
          {v}
        </button>
      ))}
    </div>
  );
}

export function Page({ title, children, actions, subtitle }) {
  return (
    <>
      <div className="page-title">
        <div>
          <h1>{title}</h1>
          {subtitle && <p>{subtitle}</p>}
        </div>
        <div className="actions">{actions}</div>
      </div>
      {children}
    </>
  );
}

export function Panel({ title, children, actions, className }) {
  return (
    <section className={cx("panel", className)}>
      {title && (
        <div className="panel-title">
          <h2>{title}</h2>
          <div className="actions">{actions}</div>
        </div>
      )}
      {children}
    </section>
  );
}

export function Empty({ children }) {
  return <div className="empty">{children}</div>;
}

export function Table({ cols, children, empty = "No matches found" }) {
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            {cols.map((c, i) => (
              <th key={i}>{c}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {children && React.Children.count(children) > 0 ? (
            children
          ) : (
            <tr>
              <td colSpan={cols.length}>
                <Empty>{empty}</Empty>
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

export function Meter({ value, max, color = "var(--green)" }) {
  return (
    <span className="meter">
      <i
        style={{
          width: Math.min(100, (value / Math.max(1, max)) * 100) + "%",
          background: color,
        }}
      />
    </span>
  );
}

export function Menu({ trigger, children, align = "", label, className = "" }) {
  const [open, set] = useState(false),
    ref = useRef(null);
  useEffect(() => {
    if (!open) return;
    const away = (e) => {
      if (!ref.current?.contains(e.target) || e.key === "Escape") set(false);
    };
    document.addEventListener("pointerdown", away);
    document.addEventListener("keydown", away);
    return () => {
      document.removeEventListener("pointerdown", away);
      document.removeEventListener("keydown", away);
    };
  }, [open]);
  return (
    <div
      className={"menu " + className}
      ref={ref}
      onClick={(e) => e.stopPropagation()}
    >
      <button
        type="button"
        aria-expanded={open}
        aria-label={label}
        className="trigger"
        onClick={() => set(!open)}
      >
        {trigger}
      </button>
      {open && (
        <div className={"popover " + align} onClick={() => set(false)}>
          {children}
        </div>
      )}
    </div>
  );
}

export function Item({ icon: Icon, children, danger, ...props }) {
  return (
    <button type="button" className={cx("item", danger && "red")} {...props}>
      {Icon && <Icon size={16} />}
      {children}
    </button>
  );
}

export function Overlay({ title, children, wide = false, close }) {
  const ref = useRef(null);
  useEffect(() => {
    const modal = ref.current;
    if (modal.showModal) modal.showModal();
    else modal.setAttribute("open", "");
    return () => modal.close?.();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-label={title}
      className={wide ? "wide" : ""}
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      onClick={(e) => {
        if (e.target === ref.current) close();
      }}
    >
      <div className="modal-body">
        <div className="modal-title">
          <h2>{title}</h2>
          <IconButton label="Close" icon={X} onClick={close} />
        </div>
        {children}
      </div>
    </dialog>
  );
}
