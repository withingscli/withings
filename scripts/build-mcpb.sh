#!/usr/bin/env bash
set -euo pipefail

version="${1:?version required}"
dist="${2:-dist}"
stage="$dist/mcpb"
bundle="wcli_${version}.mcpb"

built() {
  local matches=("$dist"/$1)
  [ -f "${matches[0]}" ] || { echo "no build output matches $dist/$1" >&2; exit 1; }
  echo "${matches[0]}"
}

rm -rf "$stage" "$dist/$bundle"
mkdir -p "$stage/server"

install -m 0755 "$(built 'wcli-universal_darwin_all/wcli')" "$stage/server/wcli"
install -m 0755 "$(built 'wcli_linux_amd64*/wcli')" "$stage/server/wcli-linux-amd64"
install -m 0755 "$(built 'wcli_linux_arm64*/wcli')" "$stage/server/wcli-linux-arm64"
install -m 0755 "$(built 'wcli_windows_amd64*/wcli.exe')" "$stage/server/wcli.exe"
install -m 0755 mcpb/launch-linux.sh "$stage/server/wcli-linux"
install -m 0644 LICENSE "$stage/LICENSE"
jq --arg version "$version" '.version = $version' mcpb/manifest.json > "$stage/manifest.json"

(cd "$stage" && zip -q -X -r "../$bundle" .)
rm -rf "$stage"
echo "built $dist/$bundle" >&2
