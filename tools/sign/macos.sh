#!/usr/bin/env bash
# Signs Tokenbit.app. MyGo runs it before it makes the disk image (macos.signCommand in mygo.json).
#   tools/sign/macos.sh <Tokenbit.app>
#
# Without more it signs for this Mac only, as a build machine does. With APPLE_TEAM, the id of a
# team in the Apple Developer Program, it has Apple notarize the app, and puts the app that comes
# back in its place. Xcode does that with the account in its settings, so no password and no key
# is needed here: Apple holds the key of the certificate.
set -euo pipefail

app="$1" team="${APPLE_TEAM:-}"
if [[ -z "$team" ]]; then
  exec codesign --force --sign - "$app"
fi

work="$(mktemp -d -t tokenbit-sign)"
trap 'rm -rf "$work"' EXIT
fail() { echo "sign: $*" >&2; exit 1; }
value() { /usr/libexec/PlistBuddy -c "Print :$1" "$app/Contents/Info.plist"; }

# Xcode takes an app from an archive. The hardened runtime is what notarizing asks for.
archive="$work/Tokenbit.xcarchive"
mkdir -p "$archive/Products/Applications"
ditto "$app" "$archive/Products/Applications/Tokenbit.app"
codesign --force --options runtime --sign - "$archive/Products/Applications/Tokenbit.app"
cat >"$archive/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>ArchiveVersion</key><integer>2</integer>
  <key>CreationDate</key><date>$(date -u +%Y-%m-%dT%H:%M:%SZ)</date>
  <key>Name</key><string>Tokenbit</string>
  <key>SchemeName</key><string>Tokenbit</string>
  <key>ApplicationProperties</key><dict>
    <key>ApplicationPath</key><string>Applications/Tokenbit.app</string>
    <key>Architectures</key><array><string>arm64</string><string>x86_64</string></array>
    <key>CFBundleIdentifier</key><string>$(value CFBundleIdentifier)</string>
    <key>CFBundleShortVersionString</key><string>$(value CFBundleShortVersionString)</string>
    <key>CFBundleVersion</key><string>$(value CFBundleVersion)</string>
    <key>SigningIdentity</key><string>-</string>
    <key>Team</key><string>$team</string>
  </dict>
</dict></plist>
PLIST
cat >"$work/options.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>method</key><string>developer-id</string>
  <key>destination</key><string>upload</string>
  <key>signingStyle</key><string>automatic</string>
  <key>teamID</key><string>$team</string>
</dict></plist>
PLIST

# Behind a locked screen Xcode does not get at its account, and says that there is none.
locked() { [[ "$(ioreg -n Root -d1)" == *'"CGSSessionScreenIsLocked"=Yes'* ]]; }
if locked; then echo "waiting until someone unlocks this Mac"; fi
while locked; do sleep 5; done

log="$work/xcodebuild.log"
xcodebuild -exportArchive -archivePath "$archive" -exportOptionsPlist "$work/options.plist" \
  -exportPath "$work/sent" -allowProvisioningUpdates >"$log" 2>&1 ||
  fail "Xcode could not sign and send the app: $(grep -A2 '^error:' "$log")"
echo "sent to Apple"

trap - EXIT # should the rest fail, the archive holds what was sent

# Xcode keeps the app that it sent in the archive. The ticket of a notarized app is public, so from
# here on neither the account nor an unlocked screen is needed. It takes a minute as a rule.
answer() {
  local sent
  sent="$(find "$archive/Submissions" -type d -name Tokenbit.app -prune 2>/dev/null | head -1)"
  if [[ -n "$sent" ]]; then
    xcrun stapler staple -q "$sent" && ditto "$sent" "$work/back/Tokenbit.app"
  else
    xcodebuild -exportNotarizedApp -archivePath "$archive" -exportPath "$work/back"
  fi
}
for _ in $(seq 80); do
  if answer >"$log" 2>&1; then break; fi
  sleep 15
done
[[ -d "$work/back/Tokenbit.app" ]] || fail "no answer from Apple within 20 minutes. The archive stays in $work: $(tail -3 "$log")"
xcrun stapler validate -q "$work/back/Tokenbit.app"
rm -rf "$app"
ditto "$work/back/Tokenbit.app" "$app"
rm -rf "$work"
echo "notarized by Apple"
