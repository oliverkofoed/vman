import React from "react";
import { Plus } from "lucide-react";
import { useApp, Button } from "./ui";

export function CreateButton() {
  const { open, diskBlocked } = useApp();
  return (
    <Button
      icon={Plus}
      variant="primary"
      disabled={diskBlocked}
      onClick={() => open("create")}
    >
      Create VM
    </Button>
  );
}
