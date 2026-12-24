#!/usr/bin/env bash
# Adds the notarized disk image to the draft of a release, and has it tried and published.
#   tools/sign/release.sh <version> <disk image>
#
# Make the image before anything is pushed, in a checkout of the commit that becomes the release:
#   make macos APPLE_TEAM=<team id>
# Then push the commit and its tag, and run this once release.yml has made the draft.
set -euo pipefail

version="${1:?name the version, like 0.1.4}" image="${2:?name the disk image}"
repo="jinhuang712/tokenbit" tag="v$version" name="tokenbit-$version.dmg"
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d -t tokenbit-release)"
trap 'hdiutil detach -quiet "$work/mount" 2>/dev/null || true; rm -rf "$work"' EXIT
fail() { echo "release: $*" >&2; exit 1; }

"$here/check.sh" "$image"
mkdir "$work/mount" "$work/release"
hdiutil attach -quiet -nobrowse -readonly -noautoopen -mountpoint "$work/mount" "$image"
built="$("$work/mount/Tokenbit.app/Contents/MacOS/Tokenbit" version | jq -r '"\(.version) \(.commit) \(.uncommitted_changes)"')"
hdiutil detach -quiet "$work/mount"
tagged="$(gh api "repos/$repo/commits/$tag" --jq .sha)"
[[ "$built" == "$version $tagged false" ]] || fail "the image holds $built, and $tag is $tagged"

cp "$image" "$work/release/$name"
gh release download "$tag" -R "$repo" -p 'tokenbit-setup-*.exe' -D "$work/release"
(cd "$work/release" && shasum -a 256 tokenbit-* | tee SHA256SUMS)
gh release upload "$tag" -R "$repo" --clobber "$work/release/$name" "$work/release/SHA256SUMS"
gh workflow run publish.yml -R "$repo" --ref "$tag"
