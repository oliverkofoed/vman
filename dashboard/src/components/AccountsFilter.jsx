import React from "react";
import { useApp, Select } from "./ui";

export function AccountsFilter({ value, set }) {
  const { data, admin } = useApp();
  return (
    admin && (
      <Select label="Account" value={value} onChange={set}>
        <option value="">All accounts</option>
        {data.accounts.map((a) => (
          <option key={a.id} value={a.id}>
            {a.name}
          </option>
        ))}
      </Select>
    )
  );
}
