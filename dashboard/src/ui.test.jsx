// @vitest-environment jsdom
import React from "react";
import { beforeAll, afterAll, afterEach, test, expect, vi } from "vitest";
import {
  render,
  screen,
  within,
  waitFor,
  cleanup,
  fireEvent,
} from "@testing-library/react";
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdtempSync, unlinkSync, rmdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { App } from "./main";
import { instructions } from "./agentInstructions";
const request = globalThis.fetch;
const dir = mkdtempSync(join(tmpdir(), "vman-tests-"));
const binary = join(dir, "server");
let server, base;
beforeAll(async () => {
  execFileSync("go", ["build", "-o", binary, "."]);
  server = spawn(binary, ["preview"], {
    env: { ...process.env, VMAN_PORT: "0", VMAN_MACHINES_DIR: "" },
  });
  base = await new Promise((resolve, reject) => {
    server.stderr.on("data", (d) => {
      const host = String(d).match(/http:\/\/127\.0\.0\.1:\d+/);
      if (host) resolve(host[0]);
    });
    server.on("exit", () => reject(Error("test preview exited")));
  });
  vi.stubGlobal("fetch", (path, opts) => request(base + path, opts));
  window.scrollTo = () => {};
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText: vi.fn(async () => {}) },
    configurable: true,
  });
}, 30000);
afterEach(cleanup);
afterAll(() => {
  server?.kill();
  unlinkSync(binary);
  rmdirSync(dir);
  vi.unstubAllGlobals();
});
const button = (name) => screen.getByRole("button", { name });

function axisTicks(plot) {
  return Array.from(
    plot.querySelectorAll(".history-scale span"),
    (el) => el.textContent,
  );
}

async function show(hash) {
  history.replaceState(null, "", "#" + hash);
  render(<App />);
  await screen.findByRole("heading", { level: 1 });
}
// A source-only test run can precede the first dashboard build.
test.runIf(existsSync("static/dist/index.html"))(
  "preview serves the embedded dashboard and its assets",
  async () => {
    const page = await request(base + "/");
    expect(page.status).toBe(200);
    const html = new DOMParser().parseFromString(
      await page.text(),
      "text/html",
    );
    for (const [selector, attr, type] of [
      ["script[type=module]", "src", "javascript"],
      ["link[rel=stylesheet]", "href", "text/css"],
      ["link[rel=icon]", "href", "image/svg+xml"],
    ]) {
      const path = html.querySelector(selector).getAttribute(attr);
      expect(path).toMatch(/^\//);
      const asset = await request(base + path);
      expect(asset.status).toBe(200);
      expect(asset.headers.get("content-type")).toContain(type);
      expect((await asset.arrayBuffer()).byteLength).toBeGreaterThan(0);
    }
  },
);

test("overview renders four stacked timelines with a consistent color per VM", async () => {
  await show("overview");
  const panel = screen.getByRole("region", { name: "VM resource history" });
  const plots = within(panel).getAllByRole("img");
  expect(plots.map((p) => p.getAttribute("aria-label"))).toEqual([
    "CPU over 24h",
    "Memory over 24h",
    "Storage over 24h",
    "Network over 24h",
  ]);
  const keys = plots.map((p) =>
    Array.from(p.querySelectorAll("path[data-vm]"), (el) => [
      el.dataset.vm,
      el.getAttribute("fill"),
    ]),
  );
  expect(keys[0].length).toBe(12);
  const capacities = () =>
    plots.slice(0, 3).map((plot) => axisTicks(plot)[0].split(" ")[0]);
  expect(capacities()).toEqual(["64", "512", "8"]);
  for (const plot of plots.slice(0, 3)) {
    expect(plot.querySelector("path").dataset.series).toBe("host-other");
  }
  expect(plots[3].querySelector('[data-series="host-other"]')).toBeNull();
  fireEvent.click(button("Highlight Other"));
  expect(plots[0].querySelector("path").getAttribute("opacity")).toBe("1");
  fireEvent.click(button("VMs only"));
  expect(capacities()).toEqual(["64", "512", "8"]);
  expect(screen.queryByRole("button", { name: "Highlight Other" })).toBeNull();
  fireEvent.click(button("Whole host"));
  for (const k of keys) expect(k).toEqual(keys[0]);
  fireEvent.click(button("7d"));
  expect(capacities()).toEqual(["64", "512", "8"]);
  expect(within(panel).getAllByRole("img", { name: /over 7d/ })).toHaveLength(
    4,
  );
  fireEvent.click(button("Highlight web-01"));
  for (const p of plots)
    expect(
      p.querySelector('path[data-vm="vm-11"]').getAttribute("opacity"),
    ).toBe("1");
  fireEvent.change(screen.getByLabelText("Account"), {
    target: { value: "alex" },
  });
  expect(
    screen
      .getByRole("region", { name: "VM resource history" })
      .querySelectorAll("path[data-vm]"),
  ).toHaveLength(8);
  expect(screen.queryByRole("button", { name: "Highlight Other" })).toBeNull();
  expect(screen.queryByText("web-01")).toBeNull();
});
test("View performance scopes all four stacks to the selected account", async () => {
  await show("accounts");
  const control = (name) =>
    within(screen.getByRole("row", { name })).getByRole("button", {
      name: "View performance",
    });
  const alex = control(/Alex Jensen/);
  const owner = control(/Oliver Kofoed/);
  fireEvent.click(alex);
  const history = () =>
    screen.getByRole("region", { name: "VM resource history" });
  const plots = within(history()).getAllByRole("img");
  expect(plots.map((p) => p.getAttribute("aria-label"))).toEqual([
    "CPU over 24h",
    "Memory over 24h",
    "Storage over 24h",
    "Network over 24h",
  ]);
  expect(plots.slice(0, 3).map((plot) => axisTicks(plot)[0])).toEqual([
    "12",
    "64",
    "1,000",
  ]);
  for (const plot of plots) {
    expect(
      Array.from(plot.querySelectorAll("path[data-vm]"), (p) => p.dataset.vm),
    ).toEqual(["vm-16", "vm-20"]);
  }
  fireEvent.click(button("Highlight design-studio"));
  fireEvent.click(button("7d"));
  expect(
    within(history()).getAllByRole("img", { name: /over 7d/ }),
  ).toHaveLength(4);
  fireEvent.click(owner);
  expect(alex.getAttribute("aria-expanded")).toBe("false");
  expect(history().querySelector('[data-vm="vm-16"]')).toBeNull();
  expect(history().querySelectorAll('[data-vm="vm-11"]')).toHaveLength(4);
  fireEvent.click(owner);
  expect(
    screen.queryByRole("region", { name: "VM resource history" }),
  ).toBeNull();
});
test("all tracks share their cursor and brush", async () => {
  await show("overview");
  const panel = screen.getByRole("region", { name: "VM resource history" });
  const plots = within(panel).getAllByRole("img");
  const track = plots[2];
  const fire = (type, x) =>
    fireEvent(track, new MouseEvent(type, { bubbles: true, clientX: x }));
  track.getBoundingClientRect = () => ({ left: 0, width: 400 });
  fire("pointermove", 100);
  const cursors = panel.querySelectorAll(".history-cursor");
  expect(cursors).toHaveLength(4);
  for (const c of cursors) expect(c.style.left).toBe("25%");
  fire("pointerdown", 100);
  fire("pointerup", 300);
  for (const plot of plots)
    expect(plot.querySelector("svg").getAttribute("viewBox")).toBe(
      "0 0 120 100",
    );
  fireEvent.click(button("Reset zoom"));
  for (const plot of plots)
    expect(plot.querySelector("svg").getAttribute("viewBox")).toBe(
      "0 0 240 100",
    );
});
test("create, stop and start VM", async () => {
  await show("machines");
  fireEvent.click(button("Create VM"));
  const dialog = within(screen.getByRole("dialog"));
  fireEvent.change(dialog.getByPlaceholderText("e.g. web-03"), {
    target: { value: "react-test" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Dedicated" }));
  expect(dialog.getByText(/One core per vCPU/)).toBeTruthy();
  fireEvent.click(dialog.getByRole("button", { name: "Create VM" }));
  await screen.findByText("VM created");
  await waitFor(() => expect(location.hash).toMatch(/#vm\//));
  expect(await screen.findByText("Pinned host CPUs")).toBeTruthy();
  fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Change CPU mode" }),
  );
  const edit = within(screen.getByRole("dialog"));
  fireEvent.click(edit.getByRole("button", { name: "Reserved" }));
  fireEvent.click(edit.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.getByText("Reserved")).toBeTruthy();
  fireEvent.click(await screen.findByRole("button", { name: "Start" }));
  expect(await screen.findByRole("button", { name: "Reboot" })).toBeTruthy();
});
test.each([
  "images",
  "networking",
  "accounts",
  "tokens",
  "activity",
  "settings",
])("renders %s", async (page) => {
  await show(page);
});
test("live instructions provision a separate SSH key even with saved account keys", () => {
  const grant = {
    vcpus: 2,
    ramGiB: 4,
    diskGiB: 12,
    lifetime: 1,
    count: 1,
    expires: 1900000000,
  };
  const actor = {
    id: "member",
    reserved: [false],
    tail: "demo.ts.net",
    keys: ["Laptop"],
  };
  const data = {
    actor: actor.id,
    address: "100.64.0.10",
    images: [{ source: "Catalog", id: "debian-stable" }],
  };
  const text = instructions(grant, "example-token", actor, data);
  const post = text.indexOf("POST /v1/vms");
  expect(text.indexOf("ssh-keygen -q -t ed25519")).toBeGreaterThan(0);
  expect(text.indexOf("ssh-keygen")).toBeLessThan(post);
  expect(text).toContain("mktemp -d");
  expect(JSON.parse(text.match(/^\{.*\}$/m)[0])).toMatchObject({
    sshPublicKey: "<contents of id_ed25519.pub>",
    image: "debian-stable",
    ttl: "1h",
  });
  expect(text).toContain("demo.ts.net");
  expect(text.indexOf("Poll GET /v1/vms/{id}")).toBeGreaterThan(post);
  expect(text).toContain("keyStatus=applied");
  expect(text).toContain("Wait for a nonempty ip");
  expect(text).toContain("StrictHostKeyChecking=yes");
  expect(text).toContain('UserKnownHostsFile="$keydir/known_hosts"');
  expect(text).toContain('"${hostKey:?}"');
  expect(text).toContain("root@$ip");
  expect(text).not.toMatch(
    /\/v1\/vms\/\{id\}\/(start|stop|reboot|clone|resize)|DELETE /,
  );
  const local = instructions(
    grant,
    "example-token",
    { ...actor, tail: "", keys: [] },
    { ...data, address: "" },
  );
  expect(local).toContain("SSH tunnel");
  expect(local).toContain("stop before creating the VM");
  expect(local).toContain("use privateIp");
  expect(local).not.toContain("Wait for a nonempty ip");
});

test("agent instructions include a working scoped VM lifecycle and reuse the token", async () => {
  await show("agents");
  fireEvent.click(
    await screen.findByRole("button", { name: "Copy instructions" }),
  );
  await waitFor(() => expect(navigator.clipboard.writeText).toHaveBeenCalled());
  const prompt = navigator.clipboard.writeText.mock.calls.at(-1)[0];
  expect(
    document.querySelector(".instructions pre").textContent === prompt,
  ).toBe(true);
  expect(screen.queryByRole("checkbox")).toBeNull();
  expect(screen.queryByText("Agent permissions")).toBeNull();
  expect(prompt).toContain(
    "API base URL: " +
      window.location.origin.replace("://localhost:", "://127.0.0.1:"),
  );
  expect(prompt).toContain("sshPublicKey");
  expect(prompt).not.toContain("root@$ip");
  expect(prompt).toContain("oliver.ts.net");
  expect(prompt).toContain("Do not connect to its example IPs");
  const authorization = prompt.match(/^Authorization: (Bearer \S+)$/m)[1];
  const example = JSON.parse(prompt.match(/^\{.*\}$/m)[0]);
  expect(example.sshPublicKey).toBe("<contents of id_ed25519.pub>");
  // A public test fixture only, formatted as a single OpenSSH line.
  example.sshPublicKey =
    "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINdamAGCsQq31Uv+08lkBzoO4XLz2qYjJa8CGmj3B1Ea vman-agent";
  const body = JSON.stringify(example);
  const headers = {
    authorization,
    "Content-Type": "application/json",
    "Idempotency-Key": "sample",
  };
  const create = await request(base + "/v1/vms", {
    method: "POST",
    headers,
    body,
  });
  expect(create.status).toBe(201);
  const vm = await create.json();
  expect(vm.account).toBe("oliver");
  expect(vm.sshKeyFingerprint).toMatch(/^SHA256:/);
  const commands = Array.from(
    prompt.matchAll(/^(POST|DELETE)\s+(\/v1\/vms\/\{id\}\S*)/gm),
  );
  for (const suffix of ["/stop", "/start", ""]) {
    const [, method, path] = commands.find(
      ([, method, path]) => path === "/v1/vms/{id}" + suffix,
    );
    const result = await request(base + path.replace("{id}", vm.id), {
      method,
      headers,
    });
    expect(result.status).toBe(200);
    if (suffix)
      expect(!!(await result.json()).started).toBe(suffix === "/start");
  }
  expect(await (await request(base + "/v1/vms", { headers })).json()).toEqual(
    [],
  );
  cleanup();
  await show("agents");
  await screen.findByRole("button", { name: "Copy instructions" });
  expect(
    document.querySelector(".instructions pre").textContent === prompt,
  ).toBe(true);
  cleanup();
  await show("tokens");
  const table = screen
    .getByRole("heading", { name: "Agent tokens" })
    .closest("section");
  fireEvent.click(within(table).getByRole("button", { name: "Revoke" }));
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Revoke agent access",
    }),
  );
  await screen.findByText("Agent access revoked");
  expect(screen.getByText("Revoked")).toBeTruthy();
  expect((await request(base + "/v1/vms", { headers })).status).toBe(401);
});
test("agent history shows revoked credentials and supports named tokens", async () => {
  await show("agents");
  await screen.findByText("Default agent");
  const create = async (name) => {
    // The token table can render before the initial credential request finishes.
    await waitFor(() => expect(button("New token").disabled).toBe(false));
    fireEvent.click(button("New token"));
    const form = within(await screen.findByRole("dialog"));
    fireEvent.change(form.getByLabelText("Token name"), {
      target: { value: name },
    });
    fireEvent.click(form.getByRole("button", { name: "Create token" }));
    await screen.findByText(name);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  };
  await create("Runner A");
  const firstText = document.querySelector(".instructions pre").textContent;
  await create("Runner B");
  await waitFor(() =>
    expect(
      document.querySelector(".instructions pre").textContent !== firstText,
    ).toBe(true),
  );
  const row = screen.getByRole("row", { name: /Runner A/ });
  fireEvent.click(within(row).getByRole("button", { name: "Use token" }));
  await waitFor(() =>
    expect(
      document.querySelector(".instructions pre")?.textContent === firstText,
    ).toBe(true),
  );
});
test("inspect aligned charts", async () => {
  await show("overview");
  fireEvent.click(button("Expand chart"));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.getAllByRole("img")).toHaveLength(4);
  fireEvent.click(dialog.getByRole("button", { name: "30d" }));
  expect(dialog.getByLabelText("Network over 30d")).toBeTruthy();
});
test("import image from URL and use in VM form", async () => {
  await show("images");
  fireEvent.click(button("Add image"));
  const d = within(screen.getByRole("dialog"));
  fireEvent.click(d.getByRole("button", { name: "Import" }));
  fireEvent.change(d.getByPlaceholderText("https://example.com/image.ext4"), {
    target: { value: "https://example.com/linux.img" },
  });
  fireEvent.change(d.getByPlaceholderText("e.g. devbox-v2"), {
    target: { value: "Custom Linux" },
  });
  fireEvent.click(d.getByRole("button", { name: "Import image" }));
  const card = (await screen.findByText("Custom Linux")).closest("section");
  fireEvent.click(within(card).getByRole("button", { name: "Create VM" }));
  expect(
    within(screen.getByRole("dialog")).getByText("Custom Linux"),
  ).toBeTruthy();
});
test("publish route to two machines and check health", async () => {
  await show("networking");
  fireEvent.click(button("Publish route"));
  const d = within(screen.getByRole("dialog"));
  fireEvent.change(d.getByDisplayValue("app.atlas.example.com"), {
    target: { value: "test.atlas.example.com" },
  });
  fireEvent.click(d.getByRole("button", { name: "Add target" }));
  fireEvent.click(d.getByRole("button", { name: "Publish route" }));
  const route = (await screen.findByText("test.atlas.example.com")).closest(
    "tr",
  );
  expect(within(route).getByText("2/2 healthy")).toBeTruthy();
});
test("switch account hides other users and admin controls", async () => {
  await show("overview");
  fireEvent.click(button("Switch account"));
  fireEvent.click(button(/Alex Jensen/));
  await screen.findByRole("link", { name: "design-studio" });
  expect(screen.queryByRole("button", { name: "Highlight Other" })).toBeNull();
  expect(screen.queryByText("web-01")).toBeNull();
  expect(screen.queryByText("Accounts")).toBeNull();
  fireEvent.click(button("Create VM"));
  const modes = within(screen.getByRole("group", { name: "CPU mode" }));
  expect(modes.queryByRole("button", { name: "Dedicated" })).toBeNull();
  expect(
    modes
      .getByRole("button", { name: "Reserved" })
      .getAttribute("aria-pressed"),
  ).toBe("true");
});

test("live state uses authenticated identity and only real controls", async () => {
  const previewFetch = globalThis.fetch;
  const state = {
    actor: "owner",
    admin: true,
    address: "100.64.0.10",
    host: "server",
    hardware: [12, 24, 500],
    factor: 1,
    reserve: { vcpus: 1, ramGiB: 2, diskGiB: 50 },
    accounts: [
      {
        id: "owner",
        name: "Live Member",
        email: "member@example.com",
        keys: [],
        domains: [],
        reserved: [false, false, false],
        vcpus: 11,
        ramGiB: 22,
        diskGiB: 450,
      },
    ],
    vms: [],
    events: [],
    routes: [],
    agents: [],
    tokens: [],
    images: [],
    history: {},
    health: {},
  };
  vi.stubGlobal("fetch", async () => ({
    ok: true,
    json: async () => structuredClone(state),
  }));
  try {
    await show("overview");
    expect(screen.queryByText("Preview mode")).toBeNull();
    expect(screen.queryByRole("button", { name: "Switch account" })).toBeNull();
    expect(screen.getAllByText("Live Member").length).toBeGreaterThan(0);
    expect(screen.getByText("No VMs to chart yet.")).toBeTruthy();
    cleanup();
    const t = Math.floor(Date.now() / 360000) * 360;
    state.hostHistory = {
      360: [
        [{ t, total: 2, capacity: 12, parts: {} }],
        null,
        [{ t, total: 128, capacity: 800, parts: {} }],
      ],
    };
    await show("overview");
    expect(button("Highlight Other")).toBeTruthy();
    expect(screen.getByText("800 GiB capacity")).toBeTruthy();
    const historyPanel = screen.getByRole("region", {
      name: "VM resource history",
    });
    const tracks = within(historyPanel).getAllByRole("img");
    expect(tracks.map(axisTicks)).toEqual([
      ["12", "6", "0"],
      ["24", "12", "0"],
      ["800", "400", "0"],
      ["1", "0.5", "0"],
    ]);
    // 128 GiB on an 800 GiB filesystem fills 16% of the plot.
    expect(tracks[2].querySelector("path").getAttribute("d")).toContain(
      "240,84.000",
    );
    cleanup();
    state.diskLimits = { warningGiB: 10, criticalGiB: 4 };
    state.diskPressure = "warning";
    await show("overview");
    expect(screen.getByText("Low disk space")).toBeTruthy();
    expect(button("Create VM").disabled).toBe(false);
    cleanup();
    state.diskPressure = "critical";
    await show("overview");
    expect(button("Create VM").disabled).toBe(true);
    expect(
      screen.getByRole("link", { name: "Review storage" }).getAttribute("href"),
    ).toBe("#settings/storage");
    cleanup();
    state.images = [
      {
        id: "base",
        name: "Base",
        source: "Catalog",
        os: "Debian",
        cached: false,
      },
    ];
    await show("images");
    expect(button("Add image").disabled).toBe(true);
    expect(button("Download").disabled).toBe(true);
    cleanup();
    state.vms = [
      {
        id: "vm-1",
        account: "owner",
        name: "builder",
        diskBytes: 12 * 2 ** 30,
        diskGiB: 20,
        vcpus: 1,
        ramGiB: 1,
        phase: "stopped",
        guestVersion: 2,
        cpuMode: "shared",
      },
    ];
    await show("vm/vm-1");
    expect(button("Clone").disabled).toBe(true);
    expect(button("Start").disabled).toBe(false);
    fireEvent.click(button("Resize"));
    expect(button("Resize VM").disabled).toBe(false);
    fireEvent.change(document.querySelector('input[name="diskGiB"]'), {
      target: { value: "21" },
    });
    expect(button("Resize VM").disabled).toBe(true);
    cleanup();
    state.freeBytes = 56 * 2 ** 30;
    state.diagnostics = {
      controller: { version: "v1.3", revision: "abc123", started: t - 100 },
      runtime: { version: "v1.2", revision: "def456", started: t - 900 },
      lastHeartbeat: t,
      runtimeHealthy: true,
      storage: "/vman/machines",
      filesystem: "ext4",
      workingBytes: 3 * 2 ** 30,
      pendingBytes: 3 * 2 ** 30,
      hostUptime: 3456,
      kernel: "6.1.0",
    };
    state.events = [{ time: t, subject: "worker-01", kind: "Resize failed" }];
    await show("settings");
    expect(screen.getByText("Runtime connected")).toBeTruthy();
    expect(screen.getByText("v1.3 · abc123")).toBeTruthy();
    expect(screen.getByText(/Different revision/)).toBeTruthy();
    expect(
      screen.getByText(/3.0 GiB available after reservations/),
    ).toBeTruthy();
    expect(screen.getByText("Critical disk pressure")).toBeTruthy();
    expect(screen.getByText(/Critical at 4 GiB/)).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: /builder 12.0 GiB/ })
        .getAttribute("href"),
    ).toBe("#vm/vm-1");
    expect(screen.getByText(/worker-01 · Resize failed/)).toBeTruthy();
    expect(screen.queryByText("Reset demo")).toBeNull();
    fireEvent.click(button("Connect"));
    const dialog = within(
      screen.getByRole("dialog", { name: "Connect Tailscale" }),
    );
    const guide = dialog
      .getByText("Set up in the Tailscale admin console")
      .closest("details");
    expect(guide.open).toBe(true);
    for (const [name, path] of [
      ["DNS", "dns"],
      ["Access controls → Tags", "acls/visual/tags"],
      ["Trust credentials", "settings/trust-credentials"],
    ]) {
      const link = dialog.getByRole("link", { name });
      expect(link.href).toBe("https://console.tailscale.com/admin/" + path);
      expect(link.target).toBe("_blank");
      expect(link.rel).toContain("noreferrer");
    }
    expect(guide.textContent).toContain("Auth Keys and Devices → Core");
    expect(guide.textContent).toContain("same VM tag for both");
    expect(dialog.getByLabelText("Device tag").value).toBe("tag:vman");
    const secret = dialog.getByLabelText("OAuth client secret");
    expect(secret.type).toBe("password");
    fireEvent.change(secret, { target: { value: "test-secret" } });
    fireEvent.click(guide.querySelector("summary"));
    expect(guide.open).toBe(false);
    expect(secret.value).toBe("test-secret");
  } finally {
    vi.stubGlobal("fetch", previewFetch);
  }
});

test("direct sign-in exchanges the code for a tab session", async () => {
  const original = globalThis.fetch;
  const requests = [];
  vi.stubGlobal("fetch", async (path, opts) => {
    requests.push([path, opts]);
    if (path === "/v1/login")
      return { ok: true, json: async () => ({ session: "example-session" }) };
    if (opts.headers["X-VMAN-Session"] === "example-session")
      return original(path, opts);
    return { ok: false, status: 401 };
  });
  try {
    history.replaceState(null, "", "#overview");
    render(<App />);
    const input = await screen.findByLabelText("Dashboard access code");
    fireEvent.change(input, { target: { value: "example-code" } });
    fireEvent.click(button("Sign in"));
    await screen.findByRole("heading", { name: "Overview" });
    expect(requests.find(([path]) => path === "/v1/login")[1].body).toBe(
      JSON.stringify({ code: "example-code" }),
    );
    expect(requests.at(-1)[1].headers["X-VMAN-Session"]).toBe(
      "example-session",
    );
    expect(button("Sign out")).toBeTruthy();
  } finally {
    sessionStorage.removeItem("vman.session");
    vi.stubGlobal("fetch", original);
  }
});

test("owner can toggle startup in preview without touching system services", async () => {
  await show("settings");
  const check = () =>
    screen.getByRole("checkbox", { name: "Start VMAN on boot" });
  expect(check().checked).toBe(false);
  fireEvent.click(check());
  await waitFor(() => expect(check().checked).toBe(true));
  await waitFor(() => expect(check().disabled).toBe(false));
  fireEvent.click(check());
  await waitFor(() => expect(check().checked).toBe(false));
});
test("create with provisioning, resize and clone through the dashboard", async () => {
  await show("machines");
  fireEvent.click(button("Create VM"));
  const modal = () => within(screen.getByRole("dialog"));
  fireEvent.change(modal().getByPlaceholderText("e.g. web-03"), {
    target: { value: "cloud-test" },
  });
  fireEvent.change(modal().getByLabelText("Automatic recovery"), {
    target: { value: "on-failure" },
  });
  fireEvent.change(modal().getByLabelText("Disk allocation"), {
    target: { value: "thin" },
  });
  fireEvent.change(modal().getByPlaceholderText(/#cloud-config/), {
    target: { value: "#!/bin/sh\necho booted" },
  });
  fireEvent.click(modal().getByRole("button", { name: "Create VM" }));
  fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
  fireEvent.click(await screen.findByRole("button", { name: "Resize" }));
  const disk = modal().getAllByRole("spinbutton")[2];
  expect(disk.min).toBe("30");
  fireEvent.change(disk, { target: { value: "35" } });
  fireEvent.click(modal().getByRole("button", { name: "Resize VM" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.click(button("Clone"));
  expect(modal().getByPlaceholderText(/#cloud-config/).value).toBe("");
  expect(modal().getAllByRole("spinbutton")[2].value).toBe("35");
  fireEvent.click(modal().getByRole("button", { name: "Clone VM" }));
  await screen.findByRole("heading", { level: 1, name: /cloud-test-copy/ });
});

test("add a server admin and revoke access from Accounts", async () => {
  await show("accounts");
  fireEvent.click(button("Add account"));
  const form = within(screen.getByRole("dialog"));
  const role = form.getByLabelText("Server role");
  expect(role.value).toBe("member");
  fireEvent.change(form.getByLabelText("Name"), {
    target: { value: "Sam Admin" },
  });
  fireEvent.change(form.getByLabelText("Tailscale identity"), {
    target: { value: "sam@example.com" },
  });
  fireEvent.change(role, { target: { value: "admin" } });
  expect(form.getByText(/stop or delete/)).toBeTruthy();
  fireEvent.click(form.getByRole("button", { name: "Add account" }));
  const row = () => within(screen.getByRole("row", { name: /Sam Admin/ }));
  await screen.findByRole("row", { name: /Sam Admin/ });
  expect(row().getByText("Server admin")).toBeTruthy();
  fireEvent.click(button("Switch account"));
  fireEvent.click(button(/^SA Sam Admin$/));
  await screen.findByRole("heading", { name: "Overview" });
  fireEvent.click(screen.getByRole("link", { name: "Accounts" }));
  await screen.findByRole("heading", { name: "Accounts" });
  expect(
    screen.queryByRole("button", { name: "Suspend Oliver Kofoed" }),
  ).toBeNull();
  fireEvent.click(button("Edit Oliver Kofoed"));
  expect(screen.queryByLabelText("Server role")).toBeNull();
  fireEvent.click(button("Cancel"));
  fireEvent.click(button("Switch account"));
  fireEvent.click(button(/^OK Oliver Kofoed$/));
  await screen.findByRole("heading", { name: "Overview" });
  fireEvent.click(screen.getByRole("link", { name: "Accounts" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Edit Sam Admin" }),
  );
  fireEvent.change(screen.getByLabelText("Server role"), {
    target: { value: "member" },
  });
  fireEvent.click(button("Save changes"));
  await waitFor(() => expect(row().queryByText("Server admin")).toBeNull());
  fireEvent.click(button("Switch account"));
  fireEvent.click(button(/^SA Sam Admin$/));
  expect(screen.queryByRole("link", { name: "Accounts" })).toBeNull();
});

test("server admins can change disk thresholds from Settings", async () => {
  await show("settings");
  fireEvent.click(button("Configure"));
  expect(screen.getByLabelText("Warning (GiB)").value).toBe("10");
  expect(screen.getByLabelText("Critical (GiB)").value).toBe("4");
  fireEvent.change(screen.getByLabelText("Critical (GiB)"), {
    target: { value: "12" },
  });
  fireEvent.click(button("Save changes"));
  await screen.findByText(/disk warning must exceed/i);
  fireEvent.change(screen.getByLabelText("Warning (GiB)"), {
    target: { value: "20" },
  });
  fireEvent.click(button("Save changes"));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.click(button("Configure"));
  expect(screen.getByLabelText("Warning (GiB)").value).toBe("20");
  expect(screen.getByLabelText("Critical (GiB)").value).toBe("12");
});
