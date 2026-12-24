#!/usr/bin/env bash
# Starts the packaged Tokenbit with the logs of a developer who does not exist, as a user would,
# and checks that it reads them, answers, stays in the menu bar and ends when asked.
#   tools/smoke/macos.sh <disk image> <version> <folder for the pictures>
# It takes pictures of the whole screen: run it on a build machine, not on your own.
set -euo pipefail

image="$1" version="$2" pictures="$3"
work="$(mktemp -d -t tokenbit-smoke)"
app="$work/Tokenbit.app"
command="$app/Contents/MacOS/Tokenbit"
export TOKENBIT_DATA_DIR="$work/home/tokenbit"
pid=""

fail() { echo "::error::$*"; exit 1; }
finish() {
  if [[ -n "$pid" ]]; then kill -9 "$pid" 2>/dev/null || true; fi
  rm -rf "$work"
}
trap finish EXIT

mkdir -p "$pictures" "$work/mount"
go run ./tools/sample "$work/home"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$work/mount" "$image"
ditto "$work/mount/Tokenbit.app" "$app"
hdiutil detach -quiet "$work/mount"
codesign --verify --deep --strict "$app"
lipo -archs "$command" | grep -q arm64 || fail "no program for Apple silicon"
lipo -archs "$command" | grep -q x86_64 || fail "no program for Intel"
[[ "$("$command" version | jq -r .version)" == "$version" ]] || fail "the program does not say $version"

HOME="$work/home" "$command" >"$pictures/app.log" 2>&1 &
pid=$!
read_all='[.sources[] | select(.files > 0)] | length >= 4 and all(.pending == 0 and .last_success != null)'
for _ in $(seq 60); do
  kill -0 "$pid" 2>/dev/null || fail "Tokenbit ended by itself: $(cat "$pictures/app.log")"
  if "$command" status 2>/dev/null | jq -e "$read_all" >/dev/null; then break; fi
  sleep 1
done
"$command" status | jq -e "$read_all" >/dev/null || fail "the logs were not read within a minute"
[[ "$("$command" usage --group-by total --from 2020-01-01 | jq '.totals.total_tokens')" -gt 1000000 ]] || fail "no usage"
[[ "$("$command" windows | jq '[.windows[].subscription] | unique | length')" -ge 4 ]] || fail "not every quota shows"
sleep 5
screencapture -x "$pictures/window.png"

# The menu bar: its panel, and that the app outlives its window. A click into the panel's own item
# closes it again; the window then closes as its red button does it.
tell() { osascript -e "tell application \"System Events\" to tell process \"Tokenbit\" to $1"; }
tell 'click menu bar item 1 of menu bar 2'
sleep 2
screencapture -x "$pictures/menu-bar.png"
tell 'click menu bar item 1 of menu bar 2'
sleep 1
tell 'click (first button of window "Tokenbit" whose subrole is "AXCloseButton")'
sleep 10
[[ "$(tell 'count windows')" == 0 ]] || fail "the window did not close"
kill -0 "$pid" 2>/dev/null || fail "Tokenbit ended with its window"
screencapture -x "$pictures/closed.png"
footprint -p "$pid" | grep -i "footprint" | head -3 | tee "$pictures/memory.txt"
ps -o rss= -p "$pid" | awk '{ printf "resident: %.0f MiB\n", $1 / 1024 }' | tee -a "$pictures/memory.txt"

# The processor time of a minute in which no tool writes. The README tells about it.
spent() { ps -o time= -p "$pid" | awk -F: '{ print $(NF-1) * 60 + $NF }'; }
before="$(spent)"
sleep 60
awk -v before="$before" -v after="$(spent)" \
  'BEGIN { printf "idle: %.2f%% of one core\n", (after - before) / 60 * 100 }' | tee -a "$pictures/memory.txt"

kill -TERM "$pid"
for _ in $(seq 10); do
  if ! kill -0 "$pid" 2>/dev/null; then pid=""; break; fi
  sleep 1
done
[[ -z "$pid" ]] || fail "Tokenbit does not end when asked"
echo "Tokenbit $version works"
