import React, { useState } from "react";
import { useApp, Page, SearchBox } from "../components/ui";
import { AccountsFilter } from "../components/AccountsFilter";
import { ActivityLog } from "../components/ActivityLog";

export function ActivityPage() {
  const { events } = useApp(),
    [q, set] = useState(""),
    [a, setA] = useState("");
  return (
    <Page title="Activity">
      <div className="actions">
        <SearchBox placeholder="Search activity" value={q} set={set} />
        <AccountsFilter value={a} set={setA} />
      </div>
      <ActivityLog
        events={events.filter(
          (e) =>
            (!a || e.account === a) &&
            (e.kind + " " + e.subject).toLowerCase().includes(q.toLowerCase()),
        )}
      />
    </Page>
  );
}
