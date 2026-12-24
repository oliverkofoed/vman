import { dashboardHeaders } from "./dashboard";
import React, { useEffect, useState, useRef } from "react";
import { createRoot } from "react-dom/client";
import {
  LayoutDashboard,
  Globe2,
  Activity,
  Users,
  KeyRound,
  LogOut,
  Settings,
  ChevronsUpDown,
  ChevronRight,
  Search,
  Bell,
  Moon,
  Sun,
  PanelLeft,
  Check,
  X,
  Server,
  SlidersHorizontal,
  CircleCheck,
  AlertCircle,
  Box,
  Disc3,
  FlaskConical,
} from "lucide-react";
import {
  AppContext,
  roleLabel,
  isOwner,
  useApp,
  Menu,
  Item,
  Avatar,
  IconButton,
  cx,
  time,
  Button,
  Empty,
} from "./ui";
import {
  Overview,
  Machines,
  Machine,
  Images,
  Networking,
  Accounts,
  ActivityPage,
  Tokens,
  Settings as Preferences,
} from "./pages";
import { AgentAccess } from "./agents";
import { Bot } from "lucide-react";
import Dialogs from "./dialogs";
import { DiskAlert } from "./Diagnostics";
import "./style.css";

const nav = [
  ["overview", "Overview", LayoutDashboard, Overview],
  ["machines", "Virtual machines", Box, Machines],
  ["images", "Images", Disc3, Images],
  ["networking", "Networking", Globe2, Networking],
  ["activity", "Activity", Activity, ActivityPage],
  ["accounts", "Accounts", Users, Accounts],
  ["agents", "Agent access", Bot, AgentAccess],
  ["tokens", "API tokens", KeyRound, Tokens],
  ["settings", "Settings", Settings, Preferences],
].map(([id, title, icon, page]) => ({ id, title, icon, page }));

function Sidebar({ page, collapse }) {
  const { data, vms, actor, admin, pages, switchActor, open } = useApp();
  return (
    <aside>
      <div className="brand">
        <img width={32} src="/mark.svg" alt="" />
        VMAN
        <IconButton label="Close menu" icon={X} onClick={collapse} />
      </div>
      <Menu
        className="server-select"
        label="Server options"
        align="left"
        trigger={
          <>
            <span className="server-icon">
              <Server size={18} />
            </span>
            <span className="server-name">
              {data.host}
              <small>
                <i className="online" />
                Online
              </small>
            </span>
            <ChevronsUpDown size={15} />
          </>
        }
      >
        <div className="menu-label">Current server</div>
        <Item icon={Server} onClick={() => (location.hash = "overview")}>
          {data.host}
          <Check size={14} />
        </Item>
        {admin && (
          <Item icon={SlidersHorizontal} onClick={() => open("host")}>
            Configure server
          </Item>
        )}
      </Menu>
      <nav>
        {["Workspace", "Management"].map((group, i) => (
          <div className="nav-section" key={group}>
            <div className="section-title">{group}</div>
            {pages
              .filter((p) => (nav.indexOf(p) < 5 ? 0 : 1) === i)
              .map(({ icon: Icon, id, title }) => (
                <a
                  href={"#" + id}
                  key={id}
                  className={cx(page.id === id && "active")}
                  aria-current={page.id === id ? "page" : undefined}
                  onClick={() => {
                    if (window.innerWidth <= 900) collapse();
                  }}
                >
                  <Icon size={18} />
                  {title}
                  {id === "machines" && (
                    <span className="count">{vms.length}</span>
                  )}
                </a>
              ))}
          </div>
        ))}
      </nav>
      <div className="sidebar-bottom">
        {data.actor ? (
          <a href="#settings" className="profile">
            <Avatar name={actor.name} />
            <span className="profile-name">
              {actor.name}
              <small>{roleLabel(actor)}</small>
            </span>
          </a>
        ) : (
          <>
            <a
              href="#settings"
              className="demo-label"
              title="Local mock server"
            >
              <FlaskConical size={15} />
              Preview mode
            </a>
            <Menu
              className="profile"
              label="Switch account"
              align="above left"
              trigger={
                <>
                  <Avatar name={actor.name} />
                  <span className="profile-name">
                    {actor.name}
                    <small>{roleLabel(actor)}</small>
                  </span>
                  <ChevronsUpDown size={15} />
                </>
              }
            >
              <div className="menu-label">Preview as</div>
              {data.accounts.map((a) => (
                <Item key={a.id} onClick={() => switchActor(a.id)}>
                  <Avatar name={a.name} />
                  {a.name}
                  {a.id === actor.id && <Check size={14} />}
                </Item>
              ))}
            </Menu>
          </>
        )}
      </div>
    </aside>
  );
}
function Topbar({ page, vm, toggle, dark, toggleDark }) {
  const { data, open, events } = useApp();
  const [seen, mark] = useState(0);
  return (
    <header>
      <IconButton label="Toggle sidebar" icon={PanelLeft} onClick={toggle} />
      <span className="divider" />
      <a className="crumb" href="#overview">
        {data.host}
      </a>
      <ChevronRight size={14} className="crumb" />
      <a className="current" href={"#" + page.id}>
        {page.title}
      </a>
      {vm && (
        <>
          <ChevronRight size={14} />
          <strong className="machine-crumb">{vm.name}</strong>
        </>
      )}
      <div className="tools">
        <button
          className="quicksearch"
          onClick={() => open("search")}
          aria-label="Search"
        >
          <Search size={16} />
          <span>Search…</span>
          <kbd>⌘ K</kbd>
        </button>
        <IconButton
          icon={dark ? Sun : Moon}
          label="Toggle theme"
          onClick={toggleDark}
        />
        {sessionStorage.getItem("vman.session") && (
          <IconButton icon={LogOut} label="Sign out" onClick={signOut} />
        )}
        <Menu
          className="notifications"
          label="Notifications"
          trigger={
            <span onClick={() => mark(events[0]?.time || 0)}>
              <Bell size={18} />
              {events[0]?.time > seen && <i />}
            </span>
          }
        >
          <div className="menu-label">Recent activity</div>
          {events.slice(0, 4).map((e, i) => (
            <Item
              key={i}
              onClick={() => {
                location.hash = data.vms.some((v) => v.id === e.ref)
                  ? "vm/" + e.ref
                  : "activity";
                mark(events[0].time);
              }}
            >
              <Activity size={15} />
              <span>
                {e.kind} · {e.subject}
                <small>{time(e.time)}</small>
              </span>
            </Item>
          ))}
          {!events.length && <Empty>No events yet</Empty>}
          <Item
            onClick={() => {
              mark(events[0]?.time || 0);
              location.hash = "activity";
            }}
          >
            View activity <ChevronRight size={14} />
          </Item>
        </Menu>
      </div>
    </header>
  );
}
const messages = {
  agent: "Agent token created",
  "revoke-agent": "Agent access revoked",
  create: "VM created",
  start: "VM started",
  reboot: "VM rebooted",
  stop: "VM stopped",
  delete: "VM deleted",
  cache: "Image cached",
  update: "Image updated",
  import: "Image imported",
  snapshot: "Image created",
  publish: "Route published",
  unpublish: "Route removed",
  domain: "Domain connected",
  account: "Account saved",
  host: "Server configuration saved",
  reset: "Demo reset",
};
async function signOut() {
  try {
    await fetch("/v1/logout", { method: "POST", headers: dashboardHeaders() });
  } finally {
    sessionStorage.removeItem("vman.session");
    location.reload();
  }
}
function SignIn({ onLogin }) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(e) {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError("");
    const code = e.currentTarget.elements.code.value.trim();
    try {
      const res = await fetch("/v1/login", {
        method: "POST",
        headers: { "X-VMAN": "1", "Content-Type": "application/json" },
        body: JSON.stringify({ code }),
      });
      const result = await res.json();
      if (!res.ok || !result.session)
        throw Error(result.error || "Unable to sign in");
      sessionStorage.setItem("vman.session", result.session);
      onLogin();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="signin">
      <form onSubmit={submit}>
        <div className="signin-logo">
          <img src="/mark.svg" width={34} height={34} alt="" />
          VMAN
        </div>
        <div>
          <h1>Sign in</h1>
          <p>{location.hostname}</p>
        </div>
        <label className="field">
          Dashboard access code
          <input
            autoFocus
            required
            name="code"
            type="password"
            autoComplete="current-password"
            placeholder="Paste your code"
          />
        </label>
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        <Button variant="primary" type="submit" disabled={busy}>
          {busy ? "Signing in…" : "Sign in"}
        </Button>
        <small>
          Use the code issued by your server owner. Keep Tailscale credentials
          for Settings.
        </small>
      </form>
    </div>
  );
}
export function App() {
  const [locked, setLocked] = useState(false);
  const [data, replace] = useState(null),
    [offline, setOffline] = useState(false),
    [now, tick] = useState(Math.floor(Date.now() / 1000)),
    [route, go] = useState(location.hash.slice(1)),
    [modal, show] = useState(null),
    [toast, setToast] = useState(null);
  const [acting, setActing] = useState("oliver"),
    [dark, theme] = useState(() => {
      try {
        return window.localStorage.getItem("vman-theme") === "dark";
      } catch {
        return false;
      }
    });
  const [sidebar, side] = useState(() => innerWidth > 900);
  const timer = useRef(),
    counter = useRef(0);
  function notify(msg, error = false) {
    clearTimeout(timer.current);
    setToast({ msg, error });
    timer.current = setTimeout(() => setToast(null), 3100);
  }
  const open = (type, props = {}) => show({ type, props });
  const close = () => show(null);
  async function refresh() {
    const n = ++counter.current;
    try {
      const res = await fetch("/v1/state", {
        headers: dashboardHeaders(),
      });
      if (
        res.status === 401 ||
        (res.status === 403 && sessionStorage.getItem("vman.session"))
      ) {
        if (counter.current === n) {
          sessionStorage.removeItem("vman.session");
          close();
          replace(null);
          setLocked(true);
        }
        return;
      }
      if (!res.ok) throw Error((await res.json()).error);
      const state = await res.json();
      if (counter.current === n) {
        if (state.actor)
          state.vms = state.vms.map((vm) => ({
            ...vm,
            history: state.history?.[vm.id] || {},
          }));
        setLocked(false);
        replace(state);
        setOffline(false);
        tick(Math.floor(Date.now() / 1000));
      }
    } catch (err) {
      if (n === counter.current)
        setOffline(err.message || "Cannot reach VMAN.");
    }
  }
  useEffect(() => {
    refresh();
    const timer = setInterval(refresh, 5000);
    const change = () => {
      go(location.hash.slice(1));
      close();
      window.scrollTo(0, 0);
      if (innerWidth <= 900) side(false);
    };
    const keys = (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        open("search");
      }
      if (e.key === "Escape" && innerWidth <= 900) side(false);
    };
    const mq = window.matchMedia?.("(min-width:901px)");
    const resize = (e) => side(e.matches);
    mq?.addEventListener("change", resize);
    window.addEventListener("keydown", keys);
    window.addEventListener("hashchange", change);
    return () => {
      clearInterval(timer);
      window.removeEventListener("keydown", keys);
      window.removeEventListener("hashchange", change);
      mq?.removeEventListener("change", resize);
    };
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    try {
      window.localStorage.setItem("vman-theme", dark ? "dark" : "light");
    } catch {
      /* Private browsing may disable storage */
    }
  }, [dark]);
  if (locked)
    return (
      <SignIn
        onLogin={() => {
          setLocked(false);
          refresh();
        }}
      />
    );
  if (!data)
    return (
      <div className="loading">
        {offline ? (
          <>
            <p>{offline}</p>
            <Button onClick={refresh}>Retry</Button>
          </>
        ) : (
          "Loading VMAN…"
        )}
      </div>
    );
  const accountById = (id) => data.accounts.find((a) => a.id === id);
  const actor = accountById(data.actor || acting) || data.accounts[0],
    admin = data.actor
      ? data.admin
      : !actor.suspended && (isOwner(actor) || actor.role === "admin");
  const vms = data.vms.filter((v) => admin || v.account === actor.id);
  const images = data.images.filter((i) => !i.owner || i.owner === actor.id);
  const events = data.events.filter((e) => admin || e.account === actor.id);
  const pages = nav.filter((p) => admin || p.id !== "accounts");
  const [name, id] = route.split("/");
  const page =
    pages.find((p) => p.id === (name === "vm" ? "machines" : name)) || pages[0];
  const Page = name === "vm" ? Machine : page.page;
  const vm = name === "vm" ? vms.find((v) => v.id === id) : null;
  document.title = (vm?.name || page.title) + " · VMAN";
  async function run(op, args = {}, key) {
    try {
      const upload = data.actor && op === "import" && args.file;
      const res = upload
        ? await fetch(
            "/v1/upload?" +
              new URLSearchParams({
                name: args.name,
                sha256: args.sha256,
                public: args.public,
              }),
            { method: "POST", headers: dashboardHeaders(), body: args.file },
          )
        : await fetch("/v1/action", {
            method: "POST",
            headers: {
              ...dashboardHeaders(),
              "Content-Type": "application/json",
              ...(key ? { "Idempotency-Key": key } : {}),
            },
            body: JSON.stringify({ op, actor: actor.id, ...args }),
          });
      const result = await res.json();
      if (!res.ok) throw Error(result.error || "Unable to complete action");
      await refresh();
      if (op === "open-agent") return result;
      if (op === "token") open("secret", { secret: result });
      else {
        close();
        notify(
          data.actor &&
            ["create", "start", "stop", "reboot", "delete"].includes(op)
            ? "VM request accepted"
            : messages[op] || "Changes saved",
        );
      }
      if (op === "delete" && name === "vm") location.hash = "machines";
      return result;
    } catch (err) {
      if (modal) throw err;
      notify(err.message, true);
    }
  }
  function switchActor(id) {
    setActing(id);
    location.hash = "overview";
    side(innerWidth > 900);
    notify("Viewing as " + accountById(id).name);
  }
  const ctx = {
    data,
    diskBlocked: ["critical", "unknown"].includes(data.diskPressure),
    actor,
    admin,
    accountById,
    events,
    images,
    vms,
    now,
    run,
    open,
    close,
    notify,
    pages,
    switchActor,
  };
  return (
    <AppContext.Provider value={ctx}>
      <div className={cx("shell", sidebar && "with-sidebar")}>
        {sidebar && (
          <>
            <button
              className="scrim"
              onClick={() => side(false)}
              aria-label="Hide navigation"
            />
            <Sidebar page={page} collapse={() => side(false)} />
          </>
        )}
        <div className="workspace">
          <Topbar
            page={page}
            vm={vm}
            toggle={() => side(!sidebar)}
            dark={dark}
            toggleDark={() => theme(!dark)}
          />
          <main key={route + actor.id}>
            {offline && (
              <div className="error-box">Connection lost. Retrying…</div>
            )}
            {data.unavailable && (
              <div role="alert" className="error-box">
                VM launch unavailable · {data.unavailable}
              </div>
            )}
            <DiskAlert settings={name === "settings"} />
            <Page id={id} />
          </main>
        </div>
        {modal && <Dialogs key={modal.type} modal={modal} />}
        {toast && (
          <div role="status" className="toast">
            {toast.error ? (
              <AlertCircle size={17} />
            ) : (
              <CircleCheck size={17} />
            )}
            {toast.msg}
          </div>
        )}
      </div>
    </AppContext.Provider>
  );
}
const root = document.getElementById("root");
if (root) createRoot(root).render(<App />);
