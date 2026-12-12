#!/bin/sh
# Regenerates PNG app icons from the SVG logo. Requires ImageMagick (magick).
set -e
cd "$(dirname "$0")/.."
render() { magick -background none -density 1200 "$1" -resize "$2x$2" "$3"; }
render public/favicon.svg 192 public/pwa-192.png
render public/favicon.svg 512 public/pwa-512.png
render scripts/maskable.svg 512 public/pwa-maskable-512.png
# apple-touch icons look best full-bleed
render scripts/maskable.svg 180 public/apple-touch-icon.png
echo "icons written to public/"
