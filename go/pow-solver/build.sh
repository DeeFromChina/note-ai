#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

OUT_DIR="dist"
mkdir -p "$OUT_DIR"

VERSION="${VERSION:-dev}"
LDFLAGS="-s -w"

build() {
  local goos="$1" goarch="$2" name="$3"
  echo "building ${goos}/${goarch} -> ${OUT_DIR}/${name}"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
    go build -trimpath -ldflags "$LDFLAGS" \
    -o "${OUT_DIR}/${name}" ./cmd/pow-solver
}

build darwin  arm64  "pow-solver-darwin-arm64"
build darwin  amd64  "pow-solver-darwin-amd64"
build windows amd64  "pow-solver-windows-amd64.exe"
build windows arm64  "pow-solver-windows-arm64.exe"
build linux   amd64  "pow-solver-linux-amd64"
build linux   arm64  "pow-solver-linux-arm64"

echo
echo "artifacts:"
ls -lh "$OUT_DIR"