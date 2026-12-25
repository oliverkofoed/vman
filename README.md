# VMAN

VMAN is a self-hosted web console and API for running [Firecracker](https://github.com/firecracker-microvm/firecracker) virtual machines on a single Linux server. Use it for long-running services or temporary machines that delete themselves after a set time.

For example, give a friend 8 vCPUs, 16 GiB of RAM and 100 GiB of disk. They can create VMs within that budget and connect them to their own Tailscale network. You can track usage by VM, account or host.

![VMAN console showing 24 hours of CPU, memory, storage and network usage across 12 simulated VMs](docs/console.png)

[Try the console with sample data](CONTRIBUTING.md#preview) · [Install](#install) · [Daily operations](#daily-operations) · [API reference](docs/operations.md#api-and-agents)

## Install

VMAN is an early project for homelabs and small, trusted teams. It runs as root.

- **Host** — Debian 13 or Ubuntu 24.04 on x86-64 with Git, KVM and TAP. Allow up to 10 GiB for the build plus space for VMs. Use ext4 or XFS for guaranteed disk allocation.
- **Console** — Join the server to Tailscale, enable [MagicDNS and HTTPS certificates](https://tailscale.com/docs/how-to/set-up-https-certificates) and allow your device to reach TCP port 8443. You can also [forward the console over SSH](docs/operations.md#ssh-dashboard) alongside HTTPS. Hosts without Tailscale support [direct HTTPS](docs/operations.md#direct-https-dashboard) or SSH.

On the server, install directly into `/vman`. The preflight check reports any missing [host tools](docs/operations.md#install-from-a-git-checkout).

```sh
sudo git clone https://github.com/oliverkofoed/vman.git /vman
sudo /vman/install.sh --check
sudo /vman/install.sh
```

Enter your personal Tailscale login email to become the server owner. The installer builds one executable, prepares reusable Debian and Ubuntu images and starts VMAN in the foreground. Leave it running and open the **HTTPS URL it prints**.

## Create your first VM

1. Paste your OpenSSH public key into **Settings → SSH keys → Add key**.
2. For SSH from your computer, [connect your tailnet](docs/operations.md#connect-a-tailnet-for-guest-ssh) under **Settings → Private network** before creating any VMs. The console and web terminal work without this step.
3. Click **Create VM**. Try `web-01` with Debian, 2 vCPUs, 4 GiB of RAM and 30 GiB of disk. Leave **Lifetime** set to **Until deleted** to keep it.
4. Once it’s running, open **Terminal** or copy the SSH command from the VM page. Check **Boot log** if startup fails.

VMs in the same account can reach each other by name, such as `web-01.vman`. To publish a web service, use **Networking** to [route a Cloudflare hostname or path](docs/operations.md#publish-a-web-service) to one or more VMs.

## Share access

- **People** — Share the host through Tailscale, then enter their login and resource limits in **Accounts → Add account**. Choose **Reserved** to hold capacity or **Shared** to use spare capacity. Send them the console URL. They add their own keys and tailnet.
- **Agents** — Paste the instructions from **Agent access** into a trusted coding agent. It can generate its own SSH key, create a VM and sign in. Each token lasts one year and manages only VMs it creates. [API tokens](docs/operations.md#api-and-agents) cover all VMs in one account.

## Daily operations

| Task | How |
| --- | --- |
| Start on boot | Enable **Settings → Server settings → Start VMAN on boot** on systemd hosts. Previously running VMs restart from disk. Stopped VMs stay off. |
| Start manually | Run `sudo /vman/run.sh` if the controller is stopped. |
| Check health | Open **Settings → Server diagnostics** for disk space, runtime status and recent failures. [Low disk space](docs/operations.md#disk-pressure-protection) can pause new allocations. |
| Update | Run `sudo git -C /vman pull --ff-only`, then `sudo /vman/build.sh`. [Restart the controller](docs/operations.md#restarts-and-host-startup) to load the update. Restarting the controller keeps guests running. Restarting the runtime interrupts them. |

> **The checkout contains your VMs.** Stop guests and VMAN before backing up the entire `/vman/machines/` directory, including the database and master key. Deleting the checkout or running `git clean -fdx` can erase every VM.

[Operator guide](docs/operations.md) · [Product spec](docs/SPEC.md) · [Contributing](CONTRIBUTING.md)
