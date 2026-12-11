#!/usr/bin/env bash
# Builds Gotato Desktop as a macOS app: one zero-cgo binary inside
# apps/desktop/build/Gotato.app, which Git ignores. The app is not signed,
# so it opens on the machine that built it. Prints the app's path.
#
# Usage: scripts/desktop-app.sh
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
app="$root/apps/desktop/build/Gotato.app"

rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
(cd "$root/apps/desktop" && CGO_ENABLED=0 go build -tags mygo_nowebview -o "$app/Contents/MacOS/gotato-desktop" ./cmd/gotato-desktop)

cat >"$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Gotato</string>
  <key>CFBundleDisplayName</key><string>Gotato</string>
  <key>CFBundleIdentifier</key><string>gotato.desktop</string>
  <key>CFBundleExecutable</key><string>gotato-desktop</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>0.1.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSPrincipalClass</key><string>NSApplication</string>
</dict>
</plist>
PLIST

echo "$app"
