#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_NAME="Koku"
BUNDLE_ID="com.sin6626.koku"
VERSION="${VERSION:-0.1.0}"
ARCH="${GOARCH:-$(uname -m)}"
if [[ "$ARCH" == "x86_64" ]]; then
  ARCH="amd64"
fi

OUT_DIR="${OUT_DIR:-$ROOT_DIR/dist}"
APP_DIR="$OUT_DIR/${APP_NAME}.app"
MACOS_DIR="$APP_DIR/Contents/MacOS"
RES_DIR="$APP_DIR/Contents/Resources"

mkdir -p "$MACOS_DIR" "$RES_DIR"

echo "==> Building $APP_NAME ($VERSION, darwin/$ARCH, CGO_ENABLED=0)..."
cd "$ROOT_DIR"
CGO_ENABLED=0 GOOS=darwin GOARCH="$ARCH" go build \
  -trimpath \
  -tags mygo_noinspector \
  -ldflags "-s -w -X github.com/egoist/mygo.production=1" \
  -o "$MACOS_DIR/$APP_NAME" \
  ./cmd/koku

chmod +x "$MACOS_DIR/$APP_NAME"

if [[ -f "$ROOT_DIR/assets/icon/koku.icns" ]]; then
  cp "$ROOT_DIR/assets/icon/koku.icns" "$RES_DIR/koku.icns"
else
  echo "error: missing assets/icon/koku.icns" >&2
  exit 1
fi

cat > "$APP_DIR/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleExecutable</key>
  <string>${APP_NAME}</string>
  <key>CFBundleIconFile</key>
  <string>koku.icns</string>
  <key>CFBundleIdentifier</key>
  <string>${BUNDLE_ID}</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>${APP_NAME}</string>
  <key>CFBundleDisplayName</key>
  <string>${APP_NAME}</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>LSApplicationCategoryType</key>
  <string>public.app-category.developer-tools</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
</dict>
</plist>
EOF

echo "==> Ad-hoc signing $APP_DIR..."
/usr/bin/codesign --force --deep --sign - "$APP_DIR"
/usr/bin/codesign --verify --verbose=2 "$APP_DIR"

if [[ "${PACKAGE_ARCHIVE:-0}" == "1" ]]; then
  ZIP_PATH="$OUT_DIR/${APP_NAME}-macos-${ARCH}.zip"
  rm -f -- "$ZIP_PATH"
  /usr/bin/ditto -c -k --sequesterRsrc --keepParent "$APP_DIR" "$ZIP_PATH"
  echo "==> Created archive: $ZIP_PATH"
fi

echo "==> Built successfully: $APP_DIR"
