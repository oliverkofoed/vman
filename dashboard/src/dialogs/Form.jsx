import React, { useState } from "react";
import {
  useApp,
  Button,
  Segments,
  resources,
  units,
  hardware,
} from "../components/ui";

export function Text({ label, hint, ...props }) {
  return (
    <label className="field">
      {label}
      <input required {...props} />
      {hint && <small>{hint}</small>}
    </label>
  );
}

export function Form({ children, submit, label, danger, disabled }) {
  const { close } = useApp();
  const [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function save(e) {
    e.preventDefault();
    if (busy || disabled) return;
    setError("");
    setBusy(true);
    try {
      await submit(Object.fromEntries(new FormData(e.currentTarget)));
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <form onSubmit={save}>
      <div className="fields">
        {children}
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
      </div>
      <div className="modal-actions">
        <Button onClick={close}>Cancel</Button>
        <Button
          disabled={busy || disabled}
          variant={danger ? "danger" : "primary"}
          type="submit"
        >
          {busy ? "Saving…" : label}
        </Button>
      </div>
    </form>
  );
}
export const sizes = (f) =>
  Object.fromEntries(resources.map((k) => [k, Number(f[k])]));

export function Sizing({ initial, minimum = 4, host = false, policy, set }) {
  const { data } = useApp();
  return (
    <div className={policy ? "policy" : "sizing"}>
      {resources.map((k, i) => (
        <div key={k}>
          <Text
            label={units[i]}
            name={k}
            type="number"
            min={host ? 0 : i === 2 && !policy ? minimum : 1}
            max={
              policy
                ? (data.hardware || hardware)[i] * 4
                : Math.max(
                    host ? initial[k] : i === 2 ? minimum : 1,
                    (data.hardware || hardware)[i],
                  )
            }
            defaultValue={initial[k]}
          />
          {policy && (
            <Segments
              label={units[i] + " policy"}
              value={policy[i] ? "Reserved" : "Shared"}
              values={["Shared", "Reserved"]}
              onChange={(v) =>
                set(policy.map((b, j) => (j === i ? v === "Reserved" : b)))
              }
            />
          )}
        </div>
      ))}
    </div>
  );
}
