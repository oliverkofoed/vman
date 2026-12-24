import React from "react";
import {
  ChevronsUpDown,
  Check,
  X,
  Server,
  SlidersHorizontal,
  FlaskConical,
} from "lucide-react";
import { roleLabel, useApp, Menu, Item, Avatar, IconButton, cx } from "./ui";

export function Sidebar({ page, collapse }) {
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
        {["Workspace", "Management"].map((group) => (
          <div className="nav-section" key={group}>
            <div className="section-title">{group}</div>
            {pages
              .filter((p) => p.group === group)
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
