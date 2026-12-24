import React from "react";
import {
  SquareTerminal,
  CopyPlus,
  Ellipsis,
  Play,
  Square,
  RotateCw,
  Trash2,
  ArrowUpRight,
  Camera,
  Globe,
  SlidersHorizontal,
} from "lucide-react";
import { useApp, Badge, Menu, Item } from "./ui";

export function Status({ vm }) {
  if (vm.phase)
    return (
      <Badge
        tone={
          vm.phase === "running"
            ? "ok"
            : vm.phase === "failed"
              ? "error"
              : "muted"
        }
      >
        {vm.phase[0].toUpperCase() + vm.phase.slice(1)}
      </Badge>
    );
  return (
    <Badge tone={vm.started ? "ok" : "muted"}>
      {vm.started ? "Running" : "Stopped"}
    </Badge>
  );
}

export function MachineMenu({ vm }) {
  const { run, open, actor, diskBlocked } = useApp();
  return (
    <Menu label={"Actions for " + vm.name} trigger={<Ellipsis size={18} />}>
      <Item icon={ArrowUpRight} onClick={() => (location.hash = "vm/" + vm.id)}>
        View details
      </Item>
      {vm.phase === "running" &&
        actor.id === vm.account &&
        vm.guestVersion >= 2 && (
          <Item icon={SquareTerminal} onClick={() => open("terminal", { vm })}>
            Terminal
          </Item>
        )}
      {(!vm.phase || vm.phase === "stopped") && !vm.started && (
        <>
          <Item icon={SlidersHorizontal} onClick={() => open("resize", { vm })}>
            Resize
          </Item>
          {vm.account === actor.id && (!vm.phase || vm.guestVersion >= 2) && (
            <Item
              disabled={diskBlocked}
              icon={CopyPlus}
              onClick={() => open("create", { source: vm })}
            >
              Clone
            </Item>
          )}
        </>
      )}
      {vm.started ? (
        <>
          <Item icon={RotateCw} onClick={() => run("reboot", { id: vm.id })}>
            Reboot
          </Item>
          <Item icon={Square} onClick={() => run("stop", { id: vm.id })}>
            Stop
          </Item>
        </>
      ) : (
        <Item icon={Play} onClick={() => run("start", { id: vm.id })}>
          Start
        </Item>
      )}
      {actor.id === vm.account && (
        <>
          {(!vm.phase || vm.phase === "stopped") && (
            <Item
              disabled={diskBlocked}
              icon={Camera}
              onClick={() => open("add-image", { vm })}
            >
              Create image
            </Item>
          )}
          <Item icon={Globe} onClick={() => open("route", { vm })}>
            Publish route
          </Item>
        </>
      )}
      <Item
        icon={Trash2}
        danger
        onClick={() =>
          open("confirm", { op: "delete", id: vm.id, name: vm.name })
        }
      >
        Delete VM
      </Item>
    </Menu>
  );
}
