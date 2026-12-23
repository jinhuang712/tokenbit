#!/bin/bash
# Makes the moving pictures of the README from the frames of TestFilms. It
# needs ffmpeg.
set -euo pipefail

out=${1:?usage: tools/films.sh FOLDER}
frames=$(mktemp -d)
trap 'rm -rf "$frames"' EXIT

draw() {
  mkdir -p "$frames/$1"
  TOKENBIT_FILMS="$frames/$1" TOKENBIT_FILM_LANGUAGE=$1 go test -count=1 -run TestFilms ./src/pages
}

# A film keeps the times of its frames, and the colors that all of it needs.
encode() {
  local list=$1/frames.txt last
  last=$(awk '$1 == "duration" { print $2 * 100 }' "$list" | tail -1)
  ffmpeg -v error -y -f concat -i "$list" -fps_mode passthrough -final_delay "$last" \
    -filter_complex 'split[a][b];[a]palettegen=stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle' "$2"
}

draw en & english=$!
draw zh & chinese=$!
wait "$english"
wait "$chinese"
mkdir -p "$out"
for language in en zh; do
  for film in tour overview models menu-bar; do
    encode "$frames/$language/$film" "$out/$film-$language.gif"
  done
done
