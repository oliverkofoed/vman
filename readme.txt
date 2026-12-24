VMAN  |  quick guide for humans and agents

This Git checkout is also the installation directory (normally /vman).
  ./vman       Linux executable with the dashboard and runtime bundled
  machines/    Private database, master key, images, VM disks and guest logs
  .build/      Local tools, caches and temporary build files
  src/         React dashboard. The Go server is in the repository root.
  README.md    Setup, API, upgrades and troubleshooting

Run as root from this directory
  ./install.sh --check     Check a new host without building or starting VMAN.
  ./install.sh             First install. Builds images and starts in foreground.
  ./vman doctor            Check KVM and the host's Tailscale connection.
  ./run.sh                 Start manually after setup. Repeat any custom flags.
  ./build.sh               Test and rebuild. Leaves running processes alone.

Open the printed https://<machine>.<tailnet>.ts.net:8443 address. The default
dashboard uses the host's Tailscale login and HTTPS. Guests use the separate
account credentials in Settings. No VMAN certificate directory is needed.

Settings > Server diagnostics shows builds, uptime and available disk space.
Check systemctl status vman vman-runtime before starting another copy.
The startup checkbox enables systemd at the next boot. For a dashboard-only
update under systemd, run systemctl restart vman after building. Restarting
vman-runtime interrupts guests. Schedule downtime first.

Check git status before editing. Preserve local changes and never expose
secrets, the database or disks. Git ignores machines/, but git clean -fdx
and deleting this checkout can DESTROY ALL VMS. Back up machines/ securely.
Use a separate development checkout for experiments and development servers.
