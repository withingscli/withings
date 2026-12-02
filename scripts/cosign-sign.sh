#!/usr/bin/env bash
set -euo pipefail

artifact="${1:?artifact path required}"
signature="${2:?signature path required}"

if [ "${WITHINGS_RELEASE_ATTEST:-}" != "1" ]; then
  echo "WITHINGS_RELEASE_ATTEST != 1: not signing $(basename "$artifact")"
  exit 0
fi

exec cosign sign-blob --yes --bundle="$signature" "$artifact"
