#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_NAME="Koku"
VERSION="${VERSION:-0.3.0}"
ARCH="${GOARCH:-amd64}"
OUT_DIR="${OUT_DIR:-$ROOT_DIR/dist}"
EXE_PATH="$OUT_DIR/${APP_NAME}.exe"
SYSO_PATH="$ROOT_DIR/cmd/koku/rsrc_windows_${ARCH}.syso"

mkdir -p "$OUT_DIR"

cleanup() {
  rm -f -- "$SYSO_PATH"
}
trap cleanup EXIT

cd "$ROOT_DIR"

if [[ ! -f "$ROOT_DIR/assets/icon/koku.ico" ]]; then
  echo "error: missing assets/icon/koku.ico" >&2
  exit 1
fi

echo "==> Generating Windows resources (icon + DPI manifest + version) for windows/$ARCH..."
env -u GOOS -u GOARCH CGO_ENABLED=0 go run ./scripts/gen_winres.go \
  -ico "$ROOT_DIR/assets/icon/koku.ico" \
  -arch "$ARCH" \
  -version "$VERSION" \
  -out "$SYSO_PATH"

echo "==> Building $APP_NAME ($VERSION, windows/$ARCH, CGO_ENABLED=0, windowsgui)..."
CGO_ENABLED=0 GOOS=windows GOARCH="$ARCH" go build \
  -trimpath \
  -tags mygo_noinspector \
  -ldflags "-s -w -H=windowsgui -X github.com/egoist/mygo.production=1" \
  -o "$EXE_PATH" \
  ./cmd/koku

if [[ "${PACKAGE_ARCHIVE:-0}" == "1" ]]; then
  ZIP_PATH="$OUT_DIR/${APP_NAME}-${VERSION}-windows-${ARCH}.zip"
  rm -f -- "$ZIP_PATH"
  if command -v zip >/dev/null 2>&1; then
    (cd "$OUT_DIR" && zip -q -j "$ZIP_PATH" "$EXE_PATH" "$ROOT_DIR/LICENSE")
  else
    python3 - "$ZIP_PATH" "$EXE_PATH" "$ROOT_DIR/LICENSE" <<'PY'
import os, sys, zipfile
zip_path, exe_path, lic_path = sys.argv[1], sys.argv[2], sys.argv[3]
with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    zf.write(exe_path, os.path.basename(exe_path))
    if os.path.exists(lic_path):
        zf.write(lic_path, "LICENSE")
PY
  fi
  echo "==> Created archive: $ZIP_PATH"
fi

echo "==> Built successfully: $EXE_PATH"
