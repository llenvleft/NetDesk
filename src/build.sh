#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
out="${1:-dist}"
app="$out/NetDesk.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp packaging/Info.plist "$app/Contents/"
cp packaging/desk.icns "$app/Contents/Resources"
MACOSX_DEPLOYMENT_TARGET=12.3 CGO_CFLAGS="-O2 -g -mmacosx-version-min=12.3" CGO_ENABLED=1 GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$app/Contents/MacOS/NetDesk" .
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-H windowsgui -s -w" -o "$out/NetDesk.exe" .
file "$app/Contents/MacOS/NetDesk" "$out/NetDesk.exe"

