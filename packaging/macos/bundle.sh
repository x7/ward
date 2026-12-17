#!/bin/sh
set -e
root=$(cd "$(dirname "$0")/../.." && pwd)
app=$2/Ward.app
icons=$(mktemp -d)/ward.iconset

mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$icons"
cp "$1" "$app/Contents/MacOS/ward"
cp "$root/packaging/macos/Info.plist" "$app/Contents/Info.plist"

for size in 16 32 128; do
    cp "$root/extension/icons/$size.png" "$icons/icon_${size}x${size}.png"
done

iconutil -c icns "$icons" -o "$app/Contents/Resources/ward.icns"
codesign --force --sign - "$app"
