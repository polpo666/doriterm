#!/usr/bin/env bash
# Notarizes a Developer ID signed host binary with an App Store Connect API key.
# Usage: macos-notarize.sh <path to host binary>
# Env:   APPLE_API_KEY (path to the AuthKey .p8 file), APPLE_API_KEY_ID, APPLE_API_ISSUER,
#        NOTARIZE_TIMEOUT_SECONDS (optional, default 2700).
#
# It submits without `notarytool --wait` and polls `notarytool info` itself, so a network error while Apple is still
# working retries instead of failing a build whose submission is fine.
set -euo pipefail

target="${1:?usage: macos-notarize.sh <path to host binary>}"
fail() {
  echo "::error title=Notarization::$1"
  exit 1
}

for name in APPLE_API_KEY APPLE_API_KEY_ID APPLE_API_ISSUER; do
  [ -n "${!name:-}" ] || fail "$name is not set"
done
[ -f "$APPLE_API_KEY" ] || fail "APPLE_API_KEY must be the path to the .p8 key file"
[ -e "$target" ] || fail "$target does not exist"

notary=(--key "$APPLE_API_KEY" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER")
name=$(basename "$target")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Upload a zip containing the signed Mach-O. Gatekeeper looks up the binary's ticket online.
file -b "$target" | grep -q '^Mach-O' || fail "expected a Mach-O binary, got $target"
upload="$work/$name.zip"
ditto -c -k --keepParent "$target" "$upload"

submitted=$(xcrun notarytool submit "$upload" "${notary[@]}" --output-format json)
id=$(jq -r '.id // empty' <<<"$submitted")
[ -n "$id" ] || fail "notarytool returned no submission id for $name: $submitted"
echo "Submitted $name for notarization as $id"

deadline=$(($(date +%s) + ${NOTARIZE_TIMEOUT_SECONDS:-2700}))
while :; do
  status=""
  if info=$(xcrun notarytool info "$id" "${notary[@]}" --output-format json 2>&1); then
    status=$(jq -r '.status // empty' <<<"$info")
  else
    echo "notarytool info failed, retrying: $info"
  fi
  case "$status" in
    Accepted) break ;;
    Invalid | Rejected)
      xcrun notarytool log "$id" "${notary[@]}" || true
      fail "Apple answered $status for $name ($id)"
      ;;
  esac
  [ "$(date +%s)" -lt "$deadline" ] || fail "$name ($id) was still ${status:-unknown} at the deadline"
  echo "$name: ${status:-unknown}"
  # Apple has no callback for a submission, so this waits between polls.
  sleep 20
done
echo "Notarization accepted for $name"
