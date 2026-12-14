#!/usr/bin/env bash
set -Eeuo pipefail

if ! git rev-parse --show-toplevel >/dev/null 2>&1; then
  echo "ERROR: run this script from inside the CheckRKNTools Git working tree." >&2
  exit 1
fi

REPO_ROOT="$(git rev-parse --show-toplevel)"
BUNDLE_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$REPO_ROOT"

PATCH_FILE="$BUNDLE_DIR/checkrkntools-agent-registry.patch"
HASH_FILE="$BUNDLE_DIR/BASELINE_FILES.sha256"

for required in "$PATCH_FILE" "$HASH_FILE"; do
  if [[ ! -f "$required" ]]; then
    echo "ERROR: required bundle file not found: $required" >&2
    exit 1
  fi
done

echo "Checking source files against the archive baseline..."
sha256sum --check "$HASH_FILE"

echo "Checking patch applicability..."
git apply --check "$PATCH_FILE"

echo "Applying Agent Registry / Enrollment increment..."
git apply "$PATCH_FILE"

echo
echo "Patch applied. Review the working tree before building:"
git status --short
