import React, { useState } from "react";
import { Button } from "./ui";

export function SignIn({ onLogin }) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(e) {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError("");
    const code = e.currentTarget.elements.code.value.trim();
    try {
      const res = await fetch("/v1/login", {
        method: "POST",
        headers: { "X-VMAN": "1", "Content-Type": "application/json" },
        body: JSON.stringify({ code }),
      });
      const result = await res.json();
      if (!res.ok || !result.session)
        throw Error(result.error || "Unable to sign in");
      sessionStorage.setItem("vman.session", result.session);
      onLogin();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="signin">
      <form onSubmit={submit}>
        <div className="signin-logo">
          <img src="/mark.svg" width={34} height={34} alt="" />
          VMAN
        </div>
        <div>
          <h1>Sign in</h1>
          <p>{location.hostname}</p>
        </div>
        <label className="field">
          Dashboard access code
          <input
            autoFocus
            required
            name="code"
            type="password"
            autoComplete="current-password"
            placeholder="Paste your code"
          />
        </label>
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        <Button variant="primary" type="submit" disabled={busy}>
          {busy ? "Signing in…" : "Sign in"}
        </Button>
        <small>
          Use the code issued by your server owner. Keep Tailscale credentials
          for Settings.
        </small>
      </form>
    </div>
  );
}
