#!/usr/bin/env bash
# Packages Gotato Desktop as macOS .dmg disk images with an Applications
# symlink and writes SHA256SUMS.txt beside them. Defaults to the host
# architecture and ad-hoc signing ("-"); pass --arch all for both Apple
# Silicon (arm64) and Intel (amd64). Prints each generated .dmg path to stdout
# (one per line), and writes status details to stderr.
#
# Usage: scripts/desktop-dmg.sh [options]
#   --arch <arm64|amd64|all>  target architecture(s) (env GOTATO_ARCH; default host arch)
#   --version <ver>           release version (env GOTATO_VERSION; default 0.1.0)
#   --build <num>             build number (env GOTATO_BUILD_NUMBER; default 1)
#   --bundle-id <id>          CFBundleIdentifier (env GOTATO_BUNDLE_ID; default gotato.desktop)
#   --out-dir <dir>           output directory (default apps/desktop/build/dist)
#   --sign <identity>         codesign identity (env APPLE_SIGN_IDENTITY; default "-")
#   -h, --help                show this help
#
# Optional notarization (requires non-ad-hoc --sign / APPLE_SIGN_IDENTITY):
#   APPLE_NOTARY_PROFILE
#   or APPLE_API_KEY_PATH + APPLE_API_KEY_ID + APPLE_API_ISSUER_ID
#   or APPLE_ID + APPLE_TEAM_ID + APPLE_APP_PASSWORD
set -euo pipefail

usage() {
  sed -n '2,21p' "$0" | sed 's/^# \{0,1\}//'
}

normalize_arch_list() {
  case "$1" in
    arm64|aarch64) echo "arm64" ;;
    amd64|x86_64)  echo "amd64" ;;
    all)           echo "amd64 arm64" ;;
    *)
      echo "desktop-dmg: unsupported arch: $1 (want arm64, amd64, or all)" >&2
      exit 2
      ;;
  esac
}

normalize_version() {
  local v="$1"
  v="${v#apps/desktop/}"
  v="${v#v}"
  if [ -z "$v" ]; then
    echo "desktop-dmg: version cannot be empty" >&2
    exit 2
  fi
  echo "$v"
}

notary_mode() {
  if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then
    echo "profile"
    return
  fi
  if [ -n "${APPLE_API_KEY_PATH:-}${APPLE_API_KEY_ID:-}${APPLE_API_ISSUER_ID:-}" ]; then
    if [ -z "${APPLE_API_KEY_PATH:-}" ] || [ -z "${APPLE_API_KEY_ID:-}" ] || [ -z "${APPLE_API_ISSUER_ID:-}" ]; then
      echo "desktop-dmg: partial App Store Connect API notarization config; set APPLE_API_KEY_PATH, APPLE_API_KEY_ID, and APPLE_API_ISSUER_ID" >&2
      exit 2
    fi
    echo "api-key"
    return
  fi
  if [ -n "${APPLE_ID:-}${APPLE_TEAM_ID:-}${APPLE_APP_PASSWORD:-}" ]; then
    if [ -z "${APPLE_ID:-}" ] || [ -z "${APPLE_TEAM_ID:-}" ] || [ -z "${APPLE_APP_PASSWORD:-}" ]; then
      echo "desktop-dmg: partial Apple ID notarization config; set APPLE_ID, APPLE_TEAM_ID, and APPLE_APP_PASSWORD" >&2
      exit 2
    fi
    echo "apple-id"
    return
  fi
  echo "none"
}

submit_notary() {
  local dmg="$1" mode="$2"
  case "$mode" in
    profile)
      xcrun notarytool submit "$dmg" --keychain-profile "$APPLE_NOTARY_PROFILE" --wait >&2
      ;;
    api-key)
      xcrun notarytool submit "$dmg" \
        --key "$APPLE_API_KEY_PATH" \
        --key-id "$APPLE_API_KEY_ID" \
        --issuer "$APPLE_API_ISSUER_ID" \
        --wait >&2
      ;;
    apple-id)
      xcrun notarytool submit "$dmg" \
        --apple-id "$APPLE_ID" \
        --team-id "$APPLE_TEAM_ID" \
        --password "$APPLE_APP_PASSWORD" \
        --wait >&2
      ;;
  esac
}

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
arch_spec="${GOTATO_ARCH:-$(uname -m)}"
version="${GOTATO_VERSION:-0.1.0}"
build_number="${GOTATO_BUILD_NUMBER:-1}"
bundle_id="${GOTATO_BUNDLE_ID:-gotato.desktop}"
out_dir="$root/apps/desktop/build/dist"
sign_identity="${APPLE_SIGN_IDENTITY:--}"

while [ "$#" -gt 0 ]; do
  case "$1" in
    --arch)
      [ "$#" -ge 2 ] || { echo "desktop-dmg: --arch requires a value" >&2; exit 2; }
      arch_spec="$2"
      shift 2
      ;;
    --version)
      [ "$#" -ge 2 ] || { echo "desktop-dmg: --version requires a value" >&2; exit 2; }
      version="$2"
      shift 2
      ;;
    --build)
      [ "$#" -ge 2 ] || { echo "desktop-dmg: --build requires a value" >&2; exit 2; }
      build_number="$2"
      shift 2
      ;;
    --bundle-id)
      [ "$#" -ge 2 ] || { echo "desktop-dmg: --bundle-id requires a value" >&2; exit 2; }
      bundle_id="$2"
      shift 2
      ;;
    --out-dir)
      [ "$#" -ge 2 ] || { echo "desktop-dmg: --out-dir requires a value" >&2; exit 2; }
      out_dir="$2"
      shift 2
      ;;
    --sign)
      [ "$#" -ge 2 ] || { echo "desktop-dmg: --sign requires a value" >&2; exit 2; }
      [ -n "$2" ] || { echo "desktop-dmg: --sign identity cannot be empty" >&2; exit 2; }
      sign_identity="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "desktop-dmg: unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

arches=$(normalize_arch_list "$arch_spec")
version=$(normalize_version "$version")
notary=$(notary_mode)

if [ "$notary" != "none" ] && [ "$sign_identity" = "-" ]; then
  echo "desktop-dmg: Apple notarization requires a Developer ID Application signing identity (--sign or APPLE_SIGN_IDENTITY), not ad-hoc '-'" >&2
  exit 2
fi

command -v hdiutil >/dev/null 2>&1 || { echo "desktop-dmg: hdiutil is required (macOS only)" >&2; exit 1; }

mkdir -p "$out_dir"
out_dir=$(cd "$out_dir" && pwd)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

dmg_names=()
dmg_paths=()

for arch in $arches; do
  stage="$work/$arch"
  mkdir -p "$stage"
  dmg_name="Gotato-${version}-darwin-${arch}.dmg"
  dmg="$out_dir/$dmg_name"

  echo "desktop-dmg: building $dmg_name" >&2
  "$root/scripts/desktop-app.sh" \
    --arch "$arch" \
    --version "$version" \
    --build "$build_number" \
    --bundle-id "$bundle_id" \
    --sign "$sign_identity" \
    --out "$stage/Gotato.app" >/dev/null

  ln -s /Applications "$stage/Applications"
  rm -f "$dmg"

  hdiutil create \
    -volname "Gotato ${version}" \
    -srcfolder "$stage" \
    -ov \
    -format UDZO \
    -imagekey zlib-level=9 \
    "$dmg" >&2

  if [ "$sign_identity" != "-" ]; then
    echo "desktop-dmg: signing $dmg_name" >&2
    codesign --force --timestamp --sign "$sign_identity" "$dmg" >&2
    codesign --verify --verbose=2 "$dmg" >&2
  fi

  if [ "$notary" != "none" ]; then
    echo "desktop-dmg: submitting $dmg_name for Apple notarization ($notary)" >&2
    submit_notary "$dmg" "$notary"
    xcrun stapler staple "$dmg" >&2
    xcrun stapler validate "$dmg" >&2
  fi

  rm -rf "$stage"
  dmg_names+=("$dmg_name")
  dmg_paths+=("$dmg")
done

(cd "$out_dir" && shasum -a 256 "${dmg_names[@]}" > SHA256SUMS.txt)

echo "desktop-dmg: summary" >&2
echo "  version: $version (build $build_number)" >&2
if [ "$sign_identity" = "-" ]; then
  echo "  signing: ad-hoc (-); notarization: skipped" >&2
else
  echo "  signing: $sign_identity; notarization: $notary" >&2
fi
for i in "${!dmg_names[@]}"; do
  size=$(wc -c <"${dmg_paths[$i]}" | awk '{printf "%.1f MB", $1 / 1048576}')
  echo "  artifact: ${dmg_names[$i]} ($size)" >&2
done
echo "  checksums: $out_dir/SHA256SUMS.txt" >&2

for p in "${dmg_paths[@]}"; do
  echo "$p"
done
