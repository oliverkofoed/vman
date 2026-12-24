import { dashboardHeaders } from "../api";
import React, { useState } from "react";
import {
  Activity,
  LogOut,
  ChevronRight,
  Search,
  Bell,
  Moon,
  Sun,
  PanelLeft,
} from "lucide-react";
import { useApp, Menu, Item, IconButton, time, Empty } from "./ui";

async function signOut() {
  try {
    await fetch("/v1/logout", { method: "POST", headers: dashboardHeaders() });
  } finally {
    sessionStorage.removeItem("vman.session");
    location.reload();
  }
}

export function Topbar({ page, vm, toggle, dark, toggleDark }) {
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
