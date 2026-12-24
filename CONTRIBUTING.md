# Working on VMAN

Use a development checkout. An installed checkout can contain every VM disk and the keys to the inventory. Keep local changes, credentials, build output and VM data out of commits. Never run `git clean -fdx` on an installation.

## Local checks

From the repository root, use Go 1.24.1 or later, Node 22.19 or later, npm, Bash and Python 3.11 or later.

```sh
npm ci --ignore-scripts
npm run check
```

The check runs shell syntax and installer tests, checks Go and Prettier formatting and module files, builds the dashboard, runs Go and React tests, vets the code and compiles the Linux amd64 controller and guest. It needs no root privileges, live provider credentials or KVM. GitHub Actions also runs `go test -race ./...` on Linux. A local race run needs a C compiler and cgo.

For a faster loop, run `go test ./internal/manager` or `npm test`. Run `npm run build` first to include the embedded asset test. Format changed files with `gofmt -w` or `npx prettier --write`.

## Preview

`npm start` builds the dashboard and starts the Go preview on [loopback](http://127.0.0.1:4321). For hot reload, leave the preview running and run `npm run dev` in another terminal. Vite prints its own URL and proxies `/v1` to the preview.

Preview uses simulated VMs and switchable identities. Keep it private. By default `go run . preview` uses memory. Set `VMAN_MACHINES_DIR` to a separate, existing absolute directory to save `vman-preview.json`. An installer-built binary has a compiled directory that takes precedence over this variable.

## Source layout

| Path | Responsibility |
| --- | --- |
| [main.go](main.go) | Embed assets and pass linker settings to the command. |
| [internal/manager](internal/manager) | Commands, accounts, API decisions, capacity, VM lifecycle, runtime coordination and preview. |
| [internal/server](internal/server) | Direct HTTPS, Tailscale and SSH dashboard access. |
| [internal/identity](internal/identity) and [internal/providers](internal/providers) | Identifier validation and generation, Tailscale and Cloudflare clients. |
| [internal/metrics](internal/metrics) and [internal/storage](internal/storage) | Host sampling, history, SQLite, image and disk operations. |
| [internal/microvm](internal/microvm) | Firecracker, networking and guest communication. |
| [cmd/guest](cmd/guest) and [internal/seed](internal/seed) | Guest service and shared boot and reporting formats. |
| [dashboard/src](dashboard/src) | React entry point, pages, dialogs, shared components, charts, styles and UI tests. |
| [scripts](scripts) | Host preflight, toolchain, runtime bundle, guest image builds and development checks. |
| [docs](docs) | [Product spec](docs/SPEC.md), [HTML version](docs/SPEC.html) and [archived delivery plan](docs/archive/PLAN.md). |

Run npm and Go commands from the repository root. Vite reads `dashboard/` and writes `static/dist/`. The Linux bundle script stages helpers in `static/runtime/`. Go embeds both at build time. Keep generated files out of Git. For installation, storage options and updates, see the [operator guide](docs/operations.md).

## Optional Linux integration tests

Run as root on a test host with KVM and a bundled VMAN binary. Use a fresh mode-0700 directory on an executable filesystem for each run. These tests write inventory, start processes and create and remove VM disks. Never point them at an installed machine directory.

For the restart test, place a copy of the prepared Debian catalog under the new directory as `catalog/`. Use absolute paths and keep them short enough for Unix sockets.

```sh
VMAN_RESTART_TEST=/path/to/disposable VMAN_TEST_BINARY="$PWD/vman" \
  go test -count=1 -run '^TestRuntimeKVM$' -timeout 5m -v ./internal/manager
```

Set `VMAN_TEST_CPU=1` for CPU placement. For a separate v2 guest lifecycle run, set `VMAN_TEST_FEATURES=debian-stable` or `VMAN_TEST_FEATURES=ubuntu-lts` with the matching catalog image. That run installs `ed` in the guest and needs network access.

For fleet and connector tests, prepare another disposable directory with both catalog images under `catalog/` and the kernel and runtime helpers under `bin/`.

```sh
VMAN_FLEET_TEST=/path/to/disposable VMAN_CONNECTOR_TEST=/path/to/disposable \
  go test -count=1 -run '^(TestRealFleet|TestConnectorCredentials)$' -timeout 5m -v ./internal/manager
```

The connector test checks local configuration and credential access. Live provider enrollment and routing require a separate deployment test.
