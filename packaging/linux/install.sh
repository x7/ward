#!/bin/sh
set -e
here=$(cd "$(dirname "$0")" && pwd)
share=${XDG_DATA_HOME:-$HOME/.local/share}

install -Dm755 "$here/ward" "$HOME/.local/bin/ward"
install -Dm644 "$here/ward.png" "$share/icons/hicolor/128x128/apps/ward.png"
install -Dm644 "$here/ward.desktop" "$share/applications/ward.desktop"
sed -i "s|^Exec=ward|Exec=$HOME/.local/bin/ward|" "$share/applications/ward.desktop"
echo "Ward is in your app menu now."
