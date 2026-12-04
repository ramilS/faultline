#!/usr/bin/env bash
set -euo pipefail

out="${1:?usage: site/build.sh <output-dir>}"
repo="$(cd "$(dirname "$0")/.." && pwd)"

rm -rf "$out"
mkdir -p "$out/screenshots"
cp -R "$repo/site/." "$out/"
rm "$out/build.sh"
cp "$repo/web/public/favicon.svg" "$out/favicon.svg"

for png in "$repo"/docs/screenshots/*.png; do
  name="$(basename "$png" .png)"
  cwebp -quiet -q 80 -resize 2000 0 "$png" -o "$out/screenshots/$name.webp"
done
