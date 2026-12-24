import React from "react";
import { useApp } from "../components/ui";
import { Form } from "./Form";

export function Confirm({ action, params: p }) {
  const { run, data } = useApp();
  return (
    <Form
      label={action[0]}
      danger
      submit={() => run(p.op, { id: p.id, name: p.name, enabled: p.enabled })}
    >
      <p>
        <strong>{p.label || p.name}</strong>
      </p>
      <p>
        {data.actor && p.op === "tail"
          ? "Remove this account’s enrollment credentials. Delete its VMs first."
          : action[1]}
      </p>
    </Form>
  );
}
