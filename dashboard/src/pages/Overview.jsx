import React, { useState } from "react";
import { ArrowRight } from "lucide-react";
import { useApp, Page, Panel } from "../components/ui";
import OverviewCharts from "../charts/OverviewCharts";
import { CreateButton } from "../components/CreateButton";
import { AccountsFilter } from "../components/AccountsFilter";
import { MachinesTable } from "../components/MachinesTable";

export function Overview() {
  const { vms, accountById, admin } = useApp();
  const [filter, set] = useState("");
  const list = vms.filter((v) => !filter || v.account === filter);
  return (
    <Page
      title="Overview"
      actions={
        <>
          <AccountsFilter value={filter} set={set} />
          <CreateButton />
        </>
      }
    >
      <OverviewCharts
        key={filter}
        machines={list}
        account={filter && admin ? accountById(filter) : null}
      />
      <Panel
        title={
          <>
            Virtual machines <span className="count">{list.length}</span>
          </>
        }
        actions={
          <a className="link" href={"#machines" + (filter ? "/" + filter : "")}>
            View all <ArrowRight size={14} />
          </a>
        }
      >
        <MachinesTable compact list={list.slice(0, 5)} />
      </Panel>
    </Page>
  );
}
