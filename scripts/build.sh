#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> Running Go tests..."
go test -v ./internal/...

echo "==> Building frontend..."
(cd frontend && npm ci --no-audit --no-fund || npm install --no-audit --no-fund)
(cd frontend && npm run build)

mkdir -p build/bin

echo "==> Cross-compiling Windows amd64 single-file EXE..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
  -tags "desktop,production" \
  -ldflags "-w -s -H windowsgui" \
  -o build/bin/sb-tunnel-gui.exe .

if [ "$(uname -s)" = "Darwin" ]; then
  echo "==> Building native macOS binary..."
  CGO_LDFLAGS="${CGO_LDFLAGS:-} -framework UniformTypeIdentifiers" go build -tags "desktop,production" -ldflags "-w -s" -o build/bin/sb-tunnel-gui-darwin .
fi

ls -lh build/bin/
