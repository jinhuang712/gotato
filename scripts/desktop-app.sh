#!/usr/bin/env bash
# Builds Gotato Desktop as a macOS .app bundle: one zero-cgo binary inside
# Gotato.app (by default apps/desktop/build/Gotato.app, which Git ignores).
# Defaults to host architecture and ad-hoc bundle signing ("-") so it builds
# and verifies locally; pass --sign / APPLE_SIGN_IDENTITY for Developer ID
# hardened-runtime signing. Prints only the final .app path to stdout.
#
# Usage: scripts/desktop-app.sh [options]
#   --arch <arm64|amd64>   target GOARCH (env GOTATO_ARCH; default host arch)
#   --version <ver>        CFBundleShortVersionString (env GOTATO_VERSION; default 0.1.0)
#   --build <num>          CFBundleVersion (env GOTATO_BUILD_NUMBER; default 1)
#   --bundle-id <id>       CFBundleIdentifier (env GOTATO_BUNDLE_ID; default gotato.desktop)
#   --out <path>           output .app bundle path (default apps/desktop/build/Gotato.app)
#   --sign <identity>      codesign identity (env APPLE_SIGN_IDENTITY; default "-")
#   --no-sign              skip codesigning
#   --no-strip             keep debug symbols (-ldflags "-s -w" omitted)
#   -h, --help             show this help
set -euo pipefail

usage() {
  sed -n '2,18p' "$0" | sed 's/^# \{0,1\}//'
}

normalize_arch() {
  case "$1" in
    arm64|aarch64) echo "arm64" ;;
    amd64|x86_64)  echo "amd64" ;;
    *)
      echo "desktop-app: unsupported arch: $1 (want arm64 or amd64)" >&2
      exit 2
      ;;
  esac
}

normalize_version() {
  local v="$1"
  v="${v#apps/desktop/}"
  v="${v#v}"
  if [ -z "$v" ]; then
    echo "desktop-app: version cannot be empty" >&2
    exit 2
  fi
  echo "$v"
}

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
arch="${GOTATO_ARCH:-$(uname -m)}"
version="${GOTATO_VERSION:-0.1.0}"
build_number="${GOTATO_BUILD_NUMBER:-1}"
bundle_id="${GOTATO_BUNDLE_ID:-gotato.desktop}"
app="$root/apps/desktop/build/Gotato.app"
sign_identity="${APPLE_SIGN_IDENTITY:--}"
do_sign=true
strip_bin=true

while [ "$#" -gt 0 ]; do
  case "$1" in
    --arch)
      [ "$#" -ge 2 ] || { echo "desktop-app: --arch requires a value" >&2; exit 2; }
      arch="$2"
      shift 2
      ;;
    --version)
      [ "$#" -ge 2 ] || { echo "desktop-app: --version requires a value" >&2; exit 2; }
      version="$2"
      shift 2
      ;;
    --build)
      [ "$#" -ge 2 ] || { echo "desktop-app: --build requires a value" >&2; exit 2; }
      build_number="$2"
      shift 2
      ;;
    --bundle-id)
      [ "$#" -ge 2 ] || { echo "desktop-app: --bundle-id requires a value" >&2; exit 2; }
      bundle_id="$2"
      shift 2
      ;;
    --out)
      [ "$#" -ge 2 ] || { echo "desktop-app: --out requires a value" >&2; exit 2; }
      app="$2"
      shift 2
      ;;
    --sign)
      [ "$#" -ge 2 ] || { echo "desktop-app: --sign requires a value" >&2; exit 2; }
      [ -n "$2" ] || { echo "desktop-app: --sign identity cannot be empty (use --no-sign to skip)" >&2; exit 2; }
      sign_identity="$2"
      do_sign=true
      shift 2
      ;;
    --no-sign)
      do_sign=false
      shift
      ;;
    --no-strip)
      strip_bin=false
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "desktop-app: unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

arch=$(normalize_arch "$arch")
version=$(normalize_version "$version")
[ -n "$build_number" ] || { echo "desktop-app: build number cannot be empty" >&2; exit 2; }
[ -n "$bundle_id" ] || { echo "desktop-app: bundle id cannot be empty" >&2; exit 2; }

assets="$root/apps/desktop/assets"

rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
app="$(cd "$(dirname "$app")" && pwd)/$(basename "$app")"

if [ "$strip_bin" = true ]; then
  (cd "$root/apps/desktop" && CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -tags mygo_nowebview -ldflags "-s -w" -o "$app/Contents/MacOS/gotato-desktop" ./cmd/gotato-desktop) >&2
else
  (cd "$root/apps/desktop" && CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -tags mygo_nowebview -o "$app/Contents/MacOS/gotato-desktop" ./cmd/gotato-desktop) >&2
fi

# The public CLI uses the same executable and Daemon as the window.
ln -s gotato-desktop "$app/Contents/MacOS/gotato"

icon_name_entry=""
if actool_bin=$(command -v actool 2>/dev/null || xcrun --find actool 2>/dev/null || { [ -x /Applications/Xcode.app/Contents/Developer/usr/bin/actool ] && echo /Applications/Xcode.app/Contents/Developer/usr/bin/actool; }); then
  if [ -d "$assets/AppIcon.icon" ]; then
    tmp_plist=$(mktemp)
    if "$actool_bin" --compile "$app/Contents/Resources" \
      --platform macosx \
      --minimum-deployment-target 13.0 \
      --app-icon AppIcon \
      --output-partial-info-plist "$tmp_plist" \
      "$assets/AppIcon.icon" >/dev/null 2>&1 && [ -f "$app/Contents/Resources/Assets.car" ]; then
      icon_name_entry=$'\n  <key>CFBundleIconName</key><string>AppIcon</string>'
    fi
    rm -f "$tmp_plist"
  fi
fi

cp "$assets/AppIcon.icns" "$app/Contents/Resources/AppIcon.icns"

cat >"$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Gotato</string>
  <key>CFBundleDisplayName</key><string>Gotato</string>
  <key>CFBundleIdentifier</key><string>${bundle_id}</string>
  <key>CFBundleExecutable</key><string>gotato-desktop</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>${icon_name_entry}
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version}</string>
  <key>CFBundleVersion</key><string>${build_number}</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key><true/>
  <key>NSHumanReadableCopyright</key><string>Copyright © Gotato contributors. Apache-2.0.</string>
  <key>NSPrincipalClass</key><string>NSApplication</string>
</dict>
</plist>
PLIST

if command -v plutil >/dev/null 2>&1; then
  plutil -lint "$app/Contents/Info.plist" >/dev/null
fi

if [ "$do_sign" = true ]; then
  if [ "$sign_identity" = "-" ]; then
    echo "desktop-app: ad-hoc signing $app ($arch)" >&2
    codesign --force --sign - "$app" >&2
  else
    echo "desktop-app: signing $app ($arch) with $sign_identity" >&2
    codesign --force --options runtime --timestamp --sign "$sign_identity" "$app" >&2
  fi
  codesign --verify --deep --strict "$app" >&2
fi

echo "$app"
