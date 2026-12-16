#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-1.0.0}"
ARCH="$(uname -m)"
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
APP_NAME="Tunnel GUI"
BUNDLE_DIR="$ROOT_DIR/build/bin/${APP_NAME}.app"
DMG_PATH="$ROOT_DIR/build/bin/Tunnel-GUI-v${VERSION}-macOS-${ARCH}.dmg"
ICON_SRC="$ROOT_DIR/build/appicon.png"

echo "==> [1/5] Generating macOS .icns icon from build/appicon.png"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
ICONSET="$TMP_DIR/iconfile.iconset"
mkdir -p "$ICONSET"

sips -z 16 16     "$ICON_SRC" --out "$ICONSET/icon_16x16.png"      >/dev/null
sips -z 32 32     "$ICON_SRC" --out "$ICONSET/icon_16x16@2x.png"   >/dev/null
sips -z 32 32     "$ICON_SRC" --out "$ICONSET/icon_32x32.png"      >/dev/null
sips -z 64 64     "$ICON_SRC" --out "$ICONSET/icon_32x32@2x.png"   >/dev/null
sips -z 128 128   "$ICON_SRC" --out "$ICONSET/icon_128x128.png"    >/dev/null
sips -z 256 256   "$ICON_SRC" --out "$ICONSET/icon_128x128@2x.png" >/dev/null
sips -z 256 256   "$ICON_SRC" --out "$ICONSET/icon_256x256.png"    >/dev/null
sips -z 512 512   "$ICON_SRC" --out "$ICONSET/icon_256x256@2x.png" >/dev/null
sips -z 512 512   "$ICON_SRC" --out "$ICONSET/icon_512x512.png"    >/dev/null
cp "$ICON_SRC"                      "$ICONSET/icon_512x512@2x.png"

iconutil -c icns "$ICONSET" -o "$TMP_DIR/iconfile.icns"

echo "==> [2/5] Building macOS native binary (${ARCH})"
rm -rf "$BUNDLE_DIR"
mkdir -p "$BUNDLE_DIR/Contents/MacOS" "$BUNDLE_DIR/Contents/Resources"

(
  cd "$ROOT_DIR"
  CGO_LDFLAGS="-framework UniformTypeIdentifiers" \
    go build -tags "desktop,production" -ldflags "-w -s" \
    -o "$BUNDLE_DIR/Contents/MacOS/tunnel-gui" .
)

echo "==> [3/5] Writing Info.plist & embedding iconfile.icns"
cp "$TMP_DIR/iconfile.icns" "$BUNDLE_DIR/Contents/Resources/iconfile.icns"
cat > "$BUNDLE_DIR/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleName</key>
  <string>${APP_NAME}</string>
  <key>CFBundleDisplayName</key>
  <string>${APP_NAME}</string>
  <key>CFBundleExecutable</key>
  <string>tunnel-gui</string>
  <key>CFBundleIdentifier</key>
  <string>io.github.blankwz.tunnel-gui</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleIconFile</key>
  <string>iconfile</string>
  <key>LSMinimumSystemVersion</key>
  <string>10.15.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSHumanReadableCopyright</key>
  <string>Copyright © 2026 blankwz</string>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsLocalNetworking</key>
    <true/>
  </dict>
</dict>
</plist>
EOF

echo "==> [4/5] Ad-hoc code-signing ${APP_NAME}.app"
codesign --force --deep --sign - "$BUNDLE_DIR"

echo "==> [5/5] Creating macOS DMG installer"
DMG_STAGE="$TMP_DIR/dmg-stage"
mkdir -p "$DMG_STAGE"
cp -R "$BUNDLE_DIR" "$DMG_STAGE/"
ln -s /Applications "$DMG_STAGE/Applications"

rm -f "$DMG_PATH"
hdiutil create -volname "${APP_NAME} v${VERSION}" \
  -srcfolder "$DMG_STAGE" \
  -ov -format UDZO \
  "$DMG_PATH" >/dev/null

echo "✓ Done:"
echo "  App Bundle: $BUNDLE_DIR"
echo "  DMG File:   $DMG_PATH"
