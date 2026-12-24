import { dashboardHeaders } from "./api";
import React, { useEffect, useState, useRef } from "react";
import { createRoot } from "react-dom/client";
import {
  Bot,
  LayoutDashboard,
  Globe2,
  Activity,
  Users,
  KeyRound,
  Settings,
  CircleCheck,
  AlertCircle,
  Box,
  Disc3,
} from "lucide-react";
import { AppContext, isOwner, cx, Button } from "./components/ui";
import { Overview } from "./pages/Overview";
import { Machine } from "./pages/Machine";
import { Machines } from "./pages/Machines";
import { Images } from "./pages/Images";
import { Accounts } from "./pages/Accounts";
import { Networking } from "./pages/Networking";
import { Tokens } from "./pages/Tokens";
import { AgentAccess } from "./pages/AgentAccess";
import { Settings as Preferences } from "./pages/Settings";
import { ActivityPage } from "./pages/Activity";
import Dialogs from "./dialogs/Dialogs";
import { DiskAlert } from "./components/Diagnostics";
import { Sidebar } from "./components/Sidebar";
import { Topbar } from "./components/Topbar";
import { SignIn } from "./components/SignIn";
import "./styles/index.css";

const nav = [
  ["Workspace", "overview", "Overview", LayoutDashboard, Overview],
  ["Workspace", "machines", "Virtual machines", Box, Machines],
  ["Workspace", "images", "Images", Disc3, Images],
  ["Workspace", "networking", "Networking", Globe2, Networking],
  ["Workspace", "activity", "Activity", Activity, ActivityPage],
  ["Management", "accounts", "Accounts", Users, Accounts],
  ["Management", "agents", "Agent access", Bot, AgentAccess],
  ["Management", "tokens", "API tokens", KeyRound, Tokens],
  ["Management", "settings", "Settings", Settings, Preferences],
].map(([group, id, title, icon, page]) => ({ group, id, title, icon, page }));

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
