#!/usr/bin/env bash
# Checks that macOS opens the app of a disk image: that Apple notarized it, and that it carries the
# ticket, which a Mac without a network reads.
#   tools/sign/check.sh <disk image>
set -euo pipefail

work="$(mktemp -d -t tokenbit-check)"
trap 'hdiutil detach -quiet "$work/mount" 2>/dev/null || true; rm -rf "$work"' EXIT
mkdir "$work/mount"
hdiutil attach -quiet -nobrowse -readonly -noautoopen -mountpoint "$work/mount" "$1"
app="$work/mount/Tokenbit.app"

codesign --verify --deep --strict --test-requirement="=notarized" "$app"
xcrun stapler validate -q "$app"
spctl --assess --type execute --verbose=2 "$app"
