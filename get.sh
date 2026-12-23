#!/usr/bin/env bash
# Installs Tokenbit from its newest GitHub release: the app into /Applications and the
# `tokenbit` command into ~/.local/bin. Run it again to update.
#   curl -fsSL https://raw.githubusercontent.com/jinhuang712/tokenbit/main/get.sh | bash
#
# It runs only from main(), at the end, so that a download cut short runs nothing.
set -euo pipefail

repo="https://github.com/jinhuang712/tokenbit"
mounted=""
work=""

# Its own text: piped into bash, the script has no file to read the comments above from.
usage() {
  cat <<'TEXT'
Installs Tokenbit from its newest GitHub release into /Applications.
  curl -fsSL https://raw.githubusercontent.com/jinhuang712/tokenbit/main/get.sh | bash -s -- [options]
  --version X.Y.Z   that release instead of the newest
  --dir <folder>    install the app there instead of /Applications
  --bin-dir <dir>   link `tokenbit` there instead of ~/.local/bin
  --no-cli          don't link `tokenbit`
TEXT
}

step() { printf '\033[1m==>\033[0m %s\n' "$*"; }
fail() { echo "get.sh: $*" >&2; exit 1; }

cleanup() {
  if [[ -n "$mounted" ]]; then hdiutil detach -quiet "$mounted" 2>/dev/null || true; fi
  if [[ -n "$work" ]]; then rm -rf "$work"; fi
}

# newest prints the version of the newest release, which GitHub's page of it redirects to.
newest() {
  local page
  page="$(curl -fsSL -o /dev/null -w '%{url_effective}' "$repo/releases/latest")" || return 1
  [[ "$page" =~ /tag/v([0-9]+\.[0-9]+\.[0-9]+)$ ]] || return 1
  echo "${BASH_REMATCH[1]}"
}

# download puts the disk image of a release into the work folder and checks it.
download() { # <version> <name>
  local files="$repo/releases/download/v$1" wanted
  curl -fsSL -o "$work/SHA256SUMS" "$files/SHA256SUMS" || fail "there is no release $1 of Tokenbit."
  wanted="$(awk -v name="$2" '$2 == name { print $1 }' "$work/SHA256SUMS")"
  [[ -n "$wanted" ]] || fail "release $1 has no $2."
  curl -fL --progress-bar -o "$work/$2" "$files/$2"
  [[ "$(shasum -a 256 "$work/$2" | cut -d' ' -f1)" == "$wanted" ]] ||
    fail "the download doesn't match the checksum of the release. Nothing was installed."
}

# install_app copies the app beside the old one and then swaps them, so that a copy that fails
# leaves the old one in place.
install_app() { # <disk image> <folder>
  local target="$2/Tokenbit.app" staging="$2/.Tokenbit.app.new" old="$2/.Tokenbit.app.old"
  mkdir "$work/mount"
  hdiutil attach -quiet -nobrowse -readonly -noautoopen -mountpoint "$work/mount" "$1"
  mounted="$work/mount"
  [[ -d "$mounted/Tokenbit.app" ]] || fail "the disk image holds no Tokenbit.app."
  rm -rf "$staging" "$old"
  ditto "$mounted/Tokenbit.app" "$staging"
  hdiutil detach -quiet "$mounted"
  mounted=""
  # Tokenbit isn't notarized, so macOS won't open it with a download mark on it.
  /usr/bin/xattr -dr com.apple.quarantine "$staging"
  if [[ -e "$target" ]]; then mv "$target" "$old"; fi
  mv "$staging" "$target"
  rm -rf "$old"
}

link_command() { # <folder of the app> <folder of the link>
  mkdir -p "$2"
  ln -sf "$1/Tokenbit.app/Contents/MacOS/Tokenbit" "$2/tokenbit"
  step "Linked $2/tokenbit"
  case ":$PATH:" in
    *":$2:"*) ;;
    *) echo "    Note: $2 isn't on your PATH." ;;
  esac
}

main() {
  local version="" app_dir="/Applications" bin_dir="$HOME/.local/bin" link=1
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --version) version="${2:?--version needs a version, like 0.1.0}"; version="${version#v}"; shift 2 ;;
      --dir) app_dir="${2:?--dir needs a folder}"; shift 2 ;;
      --bin-dir) bin_dir="${2:?--bin-dir needs a folder}"; shift 2 ;;
      --no-cli) link=0; shift ;;
      -h | --help) usage; return 0 ;;
      *) echo "get.sh: unknown option $1" >&2; exit 64 ;;
    esac
  done

  [[ "$(uname -s)" == Darwin ]] || fail "this script is for macOS. Windows has an installer: $repo/releases"
  local macos
  macos="$(sw_vers -productVersion)"
  (( ${macos%%.*} >= 13 )) || fail "Tokenbit needs macOS 13 or later. This Mac has $macos."
  if [[ -z "$version" ]]; then
    version="$(newest)" || fail "couldn't find the newest release at $repo/releases"
  fi

  mkdir -p "$app_dir"
  [[ -w "$app_dir" ]] || fail "can't write to $app_dir. Run it again with --dir ~/Applications."
  app_dir="$(cd "$app_dir" && pwd)"
  work="$(mktemp -d -t tokenbit-get)"
  trap cleanup EXIT

  step "Downloading Tokenbit $version"
  download "$version" "tokenbit-$version.dmg"
  step "Installing to $app_dir/Tokenbit.app"
  install_app "$work/tokenbit-$version.dmg" "$app_dir"
  if [[ $link -eq 1 ]]; then link_command "$app_dir" "$bin_dir"; fi

  if pgrep -xq Tokenbit; then
    step "Tokenbit $version is installed. Quit the running one and open it again."
  else
    step "Tokenbit $version is installed. Open it from $app_dir."
  fi
}

main "$@"
