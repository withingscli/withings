#!/usr/bin/env bash
# Called by GoReleaser's `signs` step: cosign-sign.sh <artifact> <signature>
#
# Keyless-signs <artifact> with cosign and writes the bundle to <signature>,
# but only when WITHINGS_RELEASE_ATTEST=1. Otherwise it exits 0 without doing
# anything, so snapshot builds and laptop releases work without cosign or an
# OIDC identity. GoReleaser's `signs` block has no disable switch of its own.
set -euo pipefail

artifact="${1:?artifact path required}"
signature="${2:?signature path required}"

if [ "${WITHINGS_RELEASE_ATTEST:-}" != "1" ]; then
  echo "WITHINGS_RELEASE_ATTEST != 1: not signing $(basename "$artifact")"
  exit 0
fi

exec cosign sign-blob --yes --bundle="$signature" "$artifact"
