#!/bin/bash
# Non-privileged development checks. Hardware tests use separate, opt-in commands.
set -euo pipefail
cd -P -- "$(dirname -- "$0")/.."
unset VMAN_MACHINES_DIR VMAN_TEST_DIR VMAN_FLEET_TEST VMAN_CONNECTOR_TEST
unset VMAN_MIGRATION_COPY VMAN_RESTART_TEST VMAN_TEST_BINARY VMAN_TEST_FEATURES VMAN_VERIFY_UNITS

for script in ./*.sh scripts/*.sh; do
    bash -n "$script"
done
python3 -B -m unittest discover -s scripts -p 'test_*.py'
unformatted=$(gofmt -l main.go cmd internal)
if [[ -n $unformatted ]]; then
    printf 'Run gofmt on these files\n%s\n' "$unformatted" >&2
    exit 1
fi
node_modules/.bin/prettier --check dashboard/src dashboard/index.html vite.config.js package.json
go mod tidy -diff
npm run build
test -s static/dist/index.html
npm test
go vet ./...

# Compile both Linux entry points without replacing the installed executable.
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
go vet ./...
go build -trimpath -o /dev/null .
go build -trimpath -o /dev/null ./cmd/guest
