import React from "react";
import { useApp } from "../components/ui";
import { Text, Form, sizes, Sizing } from "./Form";

export function AgentToken({ onCreated }) {
  const { data, actor, run } = useApp();
  return (
    <Form
      label="Create token"
      submit={async (f) => {
        const result = await run(
          "agent",
          data.actor
            ? {
                grant: {
                  name: f.name,
                  ...sizes(f),
                  lifetime: +f.lifetime,
                  count: +f.count,
                  power: !!f.power,
                  clone: !!f.clone,
                  resize: !!f.resize,
                  delete: !!f.delete,
                },
              }
            : { name: f.name },
        );
        onCreated(result);
      }}
    >
      <Text
        autoFocus
        label="Token name"
        name="name"
        placeholder="Build agent"
        maxLength={60}
      />
      {data.actor && (
        <>
          <Sizing
            initial={{
              vcpus: Math.min(2, actor.vcpus),
              ramGiB: Math.min(4, actor.ramGiB),
              diskGiB: Math.min(30, actor.diskGiB),
            }}
          />
          <Text
            label="VM count"
            name="count"
            type="number"
            defaultValue="2"
            min="1"
            max="100"
          />
          <Text
            label="Maximum lifetime in hours"
            name="lifetime"
            type="number"
            defaultValue="2"
            min="1"
            max="168"
          />
          <label>
            <input type="checkbox" name="power" defaultChecked /> Allow start,
            stop and reboot
          </label>
          <label>
            <input type="checkbox" name="clone" /> Allow cloning stopped VMs
          </label>
          <label>
            <input type="checkbox" name="resize" /> Allow resizing stopped VMs
          </label>
          <label>
            <input type="checkbox" name="delete" defaultChecked /> Allow
            deletion
          </label>
        </>
      )}
      <p>This token lasts one year and can manage only VMs it creates.</p>
    </Form>
  );
}
