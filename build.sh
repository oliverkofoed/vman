#!/bin/bash
set -euo pipefail
cd -P -- "$(dirname -- "$0")"
exec "$PWD/install.sh" --build-only "$@"
