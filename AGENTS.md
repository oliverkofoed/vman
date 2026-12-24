# VMAN repository guide

- Check `git status` before editing. A checkout can also be the installation. Preserve user changes and leave `machines/`, credentials, the installed binary and running services alone during development. Never run `git clean -fdx` here.
- Work from the repository root. See [Contributing](CONTRIBUTING.md) for the source map and test commands. Use `npm ci --ignore-scripts` for dependencies and `npm run check` for verification.
- Keep the root Go entry point, embed paths and installer linker flags in sync. Preserve API field names, stored records and controller compatibility with a running runtime when refactoring.
- Keep authorization, quotas and VM transitions in `internal/manager`. Exercise both dashboard and bearer requests when changing shared policy. Keep simulated identities and inventory in preview mode.
- Edit React sources under `dashboard/src/`. Leave generated assets under `static/` out of commits. Update the operator guide and both product specs when behavior changes.
- Use only disposable test directories for KVM and migration tests. Report which checks ran and any live integrations that remain unverified.
