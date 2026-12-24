import React from "react";
import { useApp, Button, CopyButton } from "../components/ui";

export function TokenSecret({ secret }) {
  const { data, close } = useApp();
  return (
    <div className="fields">
      <p>
        Copy this token now. It can manage your account’s{" "}
        {data.actor ? "" : "simulated "}VMs until revoked.
      </p>
      <div className="command">
        <code>{secret}</code>
        <CopyButton text={secret} />
      </div>
      <Button onClick={close}>Done</Button>
    </div>
  );
}
