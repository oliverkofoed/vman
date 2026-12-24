import React from "react";
import { Plus, KeyRound } from "lucide-react";
import {
  useApp,
  Page,
  Panel,
  Table,
  Button,
  CopyButton,
  time,
} from "../components/ui";
import { AgentTokens } from "../components/AgentTokens";

export function Tokens() {
  const { actor, data, open } = useApp();
  const example =
    'curl -H "Authorization: Bearer $VMAN_TOKEN" ' +
    window.location.origin +
    "/v1/vms";
  return (
    <Page
      title="API tokens"
      subtitle="Issue and revoke credentials for your account."
      actions={
        <Button icon={Plus} variant="primary" onClick={() => open("token")}>
          Create token
        </Button>
      }
    >
      <Panel>
        <Table
          cols={["Name", "Token prefix", "Created", ""]}
          empty="No API tokens"
        >
          {data.tokens
            .filter((t) => t.account === actor.id)
            .map((t) => (
              <tr key={t.id}>
                <td>
                  <span className="flex">
                    <KeyRound size={15} />
                    {t.name}
                  </span>
                </td>
                <td className="mono">
                  {data.actor ? "vman_" : "vman_demo_"}
                  {t.id}••••
                </td>
                <td>{time(t.created)}</td>
                <td>
                  <Button
                    variant="danger-text"
                    onClick={() =>
                      open("confirm", { name: t.name, id: t.id, op: "revoke" })
                    }
                  >
                    Revoke
                  </Button>
                </td>
              </tr>
            ))}
        </Table>
      </Panel>
      <AgentTokens />
      <Panel className="inset">
        <h2>List virtual machines</h2>
        <div className="command">
          <code>{example}</code>
          <CopyButton text={example} />
        </div>
        <p>
          New tokens can manage this account’s {data.actor ? "" : "simulated "}
          VMs. Use Agent access for narrower permissions.
        </p>
      </Panel>
    </Page>
  );
}
