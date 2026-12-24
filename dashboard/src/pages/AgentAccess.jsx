import React, { useEffect, useRef, useState } from "react";
import { Check, Clipboard, Plus } from "lucide-react";
import { Button, Page, Panel, useApp } from "../components/ui";
import { AgentTokens } from "../components/AgentTokens";
import { instructions } from "../agentInstructions";

export function AgentAccess() {
  const { actor, data, now, run, notify, open } = useApp();
  const [issued, setIssued] = useState(null);
  const [busy, setBusy] = useState(true);
  const [copied, setCopied] = useState(false);
  const [failed, setFailed] = useState(false);
  const requested = useRef(false);
  const grant = data.agents?.find(
    (g) =>
      g.id === issued?.grant.id &&
      g.account === actor.id &&
      !g.revoked &&
      g.expires > now,
  );
  const text = grant ? instructions(grant, issued.secret, actor, data) : "";
  function display(result) {
    setCopied(false);
    setIssued(result);
    setFailed(result === undefined);
    setBusy(false);
  }
  async function select(id) {
    setBusy(true);
    display(await run("open-agent", { id }));
  }
  useEffect(() => {
    if (requested.current) return;
    requested.current = true;
    select();
  }, []);

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      notify("Select the text and copy it manually.", true);
    }
  }

  return (
    <Page
      title="Agent access"
      subtitle="Tokens last one year. Share these instructions only with a trusted agent."
      actions={
        <>
          <Button
            icon={Plus}
            disabled={busy}
            onClick={() => open("agent", { onCreated: display })}
          >
            New token
          </Button>
          {text && (
            <Button
              disabled={busy}
              variant="primary"
              icon={copied ? Check : Clipboard}
              onClick={copy}
            >
              {copied ? "Copied" : "Copy instructions"}
            </Button>
          )}
        </>
      }
    >
      <AgentTokens selected={grant?.id} select={select} busy={busy} />
      <Panel className="instructions inset">
        {busy ? (
          <p>Preparing instructions…</p>
        ) : failed ? (
          <div className="spread">
            <p>Unable to load agent access.</p>
            <Button onClick={() => select()}>Retry</Button>
          </div>
        ) : text ? (
          <pre>{text}</pre>
        ) : (
          <p>Select an active token or create a new one to get instructions.</p>
        )}
      </Panel>
    </Page>
  );
}
