#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

OUT_DIR="${OUT_DIR:-dist}"
mkdir -p "$OUT_DIR"

VERSION="${VERSION:-dev}"
LDFLAGS="-s -w"
if [ -n "$VERSION" ]; then
  LDFLAGS="${LDFLAGS} -X noteai/internal/version.Version=${VERSION}"
fi

APP_NAME="Note AI"
BUNDLE_ID="com.noteai.app"

ensure_windows_resources() {
  local cmd_dir="$1"
  [ -f "assets/NoteAI.ico" ] || return 0
  local arch
  for arch in amd64 arm64; do
    local syso="${cmd_dir}/rsrc_windows_${arch}.syso"
    if [ -f "$syso" ] && [ "$syso" -nt "assets/NoteAI.ico" ]; then
      continue
    fi
    echo "embedding windows icon (${arch}) -> ${syso}"
    go run github.com/akavel/rsrc@v0.10.2 -arch "$arch" \
      -ico "assets/NoteAI.ico" -o "$syso"
  done
}

ensure_windows_resources "cmd/note-ai"
ensure_windows_resources "cmd/note-ai-migrate"

build() {
  local goos="$1" goarch="$2" name="$3"
  echo "building ${goos}/${goarch} -> ${OUT_DIR}/${name}"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "$LDFLAGS" \
    -o "${OUT_DIR}/${name}" ./cmd/note-ai

  local migrate_name="${name/note-ai/note-ai-migrate}"
  echo "building ${goos}/${goarch} -> ${OUT_DIR}/${migrate_name}"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "$LDFLAGS" \
    -o "${OUT_DIR}/${migrate_name}" ./cmd/note-ai-migrate
}

build darwin  arm64 "note-ai-darwin-arm64"
build darwin  amd64 "note-ai-darwin-amd64"
build windows amd64 "note-ai-windows-amd64.exe"
build windows arm64 "note-ai-windows-arm64.exe"
build linux   amd64 "note-ai-linux-amd64"
build linux   arm64 "note-ai-linux-arm64"

package_macos_app() {
  local arch="$1"
  local source="${OUT_DIR}/note-ai-darwin-${arch}"
  local migrate_source="${OUT_DIR}/note-ai-migrate-darwin-${arch}"
  local app_dir="${OUT_DIR}/${APP_NAME}.app"

  echo "packaging ${app_dir} (${arch})"
  rm -rf "$app_dir"
  mkdir -p "${app_dir}/Contents/MacOS" "${app_dir}/Contents/Resources"
  cp "$source" "${app_dir}/Contents/MacOS/note-ai"
  chmod +x "${app_dir}/Contents/MacOS/note-ai"

  if [ -f "$migrate_source" ]; then
    cp "$migrate_source" "${app_dir}/Contents/Resources/note-ai-migrate"
    chmod +x "${app_dir}/Contents/Resources/note-ai-migrate"
  fi

  if [ -f ".env.example" ]; then
    cp ".env.example" "${app_dir}/Contents/Resources/.env"
  fi

  if [ -f "assets/NoteAI.icns" ]; then
    cp "assets/NoteAI.icns" "${app_dir}/Contents/Resources/NoteAI.icns"
  fi

  cat > "${app_dir}/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>${APP_NAME}</string>
	<key>CFBundleDisplayName</key>
	<string>${APP_NAME}</string>
	<key>CFBundleIdentifier</key>
	<string>${BUNDLE_ID}</string>
	<key>CFBundleExecutable</key>
	<string>note-ai</string>
	<key>CFBundleIconFile</key>
	<string>NoteAI</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${VERSION}</string>
	<key>CFBundleVersion</key>
	<string>${VERSION}</string>
	<key>LSMinimumSystemVersion</key>
	<string>11.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>LSUIElement</key>
	<true/>
</dict>
</plist>
PLIST

  if command -v codesign >/dev/null 2>&1; then
    codesign --force --deep --sign - "$app_dir" >/dev/null 2>&1 || \
      echo "codesign skipped (ad-hoc signing unavailable)"
  fi
}

if [ "$(uname -s)" = "Darwin" ]; then
  APP_ARCH="${APP_ARCH:-$(uname -m)}"
  case "$APP_ARCH" in
    arm64) package_macos_app arm64 ;;
    *) package_macos_app amd64 ;;
  esac
fi

echo
echo "artifacts (version: ${VERSION}):"
ls -lh "$OUT_DIR"