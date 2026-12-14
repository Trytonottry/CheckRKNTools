#!/usr/bin/env bash
set -euo pipefail

PATCH_FILE="${1:-$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/checkrkntools-distributed-jobs.patch}"

if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    echo "ERROR: run this script from inside the CheckRKNTools Git working tree." >&2
    exit 1
fi
if [[ ! -f "$PATCH_FILE" ]]; then
    echo "ERROR: patch file not found: $PATCH_FILE" >&2
    exit 1
fi

echo "Checking patch applicability against the current Agent Registry working tree..."
git apply --check "$PATCH_FILE"
echo "Applying distributed scan jobs increment..."
git apply "$PATCH_FILE"
echo
echo "Patch applied. Review the working tree; do not stage local IP lists, config files, secrets, MMDB or reports."
git status --short
