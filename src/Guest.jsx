import React, { useEffect, useRef, useState } from "react";
import { dashboard } from "./dashboard";
import { Button, useApp } from "./ui";
import { Clipboard, Copy, Unplug } from "lucide-react";
import "@xterm/xterm/css/xterm.css";

export function BootLog({ vm }) {
  const [body, set] = useState("Reading console…");
  useEffect(() => {
    const ctrl = new AbortController();
    dashboard("boot-log?id=" + encodeURIComponent(vm.id), null, ctrl.signal)
      .then((text) => set(text.replace(/\x1b\[[0-9;]*m/g, "")))
      .catch((e) => set(e.message));
    return () => ctrl.abort();
  }, [vm.id]);
  return <pre className="boot-log">{body}</pre>;
}

export function Terminal({ vm }) {
  const { close } = useApp();
  const node = useRef(null),
    terminal = useRef(null);
  const [status, set] = useState("Connecting…"),
    [error, fail] = useState("");
  useEffect(() => {
    let ws, observer, term;
    const ctrl = new AbortController();
    const start = async () => {
      const [{ Terminal }, { FitAddon }] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
      ]);
      if (ctrl.signal.aborted) return;
      const ticket = await dashboard(
        "terminal-ticket",
        { id: vm.id },
        ctrl.signal,
      );
      if (ctrl.signal.aborted) return;
      term = new Terminal({
        cursorBlink: true,
        fontFamily: "Plex,monospace",
        fontSize: 14,
        theme: {
          background: "#0c141b",
          foreground: "#dfebe7",
          cursor: "#89e8b3",
        },
        scrollback: 3000,
      });
      terminal.current = term;
      const fit = new FitAddon();
      term.loadAddon(fit);
      term.open(node.current);
      const url = new URL("/v1/terminal", location.href);
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
      ws = new WebSocket(url);
      ws.binaryType = "arraybuffer";
      ws.onopen = () => {
        ws.send(
          JSON.stringify({
            ticket,
            session: sessionStorage.getItem("vman.session") || "",
          }),
        );
        const encoder = new TextEncoder();
        term.onData((str) => {
          if (ws.readyState === 1) ws.send(encoder.encode(str));
        });
        const resize = () => {
          fit.fit();
          if (ws.readyState === 1) ws.send(term.rows + " " + term.cols);
        };
        observer = new ResizeObserver(resize);
        observer.observe(node.current);
        resize();
        term.focus();
      };
      ws.onmessage = (e) => {
        set("Connected");
        term.write(new Uint8Array(e.data));
      };
      ws.onclose = () => {
        if (!ctrl.signal.aborted)
          set("Disconnected · Check the boot log if the guest is unreachable.");
      };
    };
    start().catch((e) => {
      if (!ctrl.signal.aborted) set(e.message);
    });
    return () => {
      ctrl.abort();
      observer?.disconnect();
      ws?.close();
      term?.dispose();
      terminal.current = null;
    };
  }, [vm.id]);
  async function clipboard(paste) {
    try {
      fail("");
      if (paste) terminal.current?.paste(await navigator.clipboard.readText());
      else if (terminal.current?.hasSelection())
        await navigator.clipboard.writeText(terminal.current.getSelection());
      else fail("Select terminal text to copy.");
      terminal.current?.focus();
    } catch {
      fail("Clipboard permission required.");
    }
  }
  return (
    <>
      <div className="guest-terminal" ref={node} />
      <div className="modal-actions">
        <small role="status">{error || status}</small>
        <Button icon={Copy} onClick={() => clipboard(false)}>
          Copy
        </Button>
        <Button icon={Clipboard} onClick={() => clipboard(true)}>
          Paste
        </Button>
        <Button icon={Unplug} onClick={close}>
          Disconnect
        </Button>
      </div>
    </>
  );
}
