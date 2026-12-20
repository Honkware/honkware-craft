#!/usr/bin/env bash
set -euo pipefail

VERSION="4.0.0"
REPO="Honkware/lilskil"
CACHE_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/lilskil/bin"
BIN_PATH="$CACHE_DIR/lilskil-${VERSION}"

# 1. Prefer lilskil already on PATH
if command -v lilskil >/dev/null 2>&1; then
  exec lilskil "$@"
fi

# 2. Prefer cached versioned binary
if [ -x "$BIN_PATH" ]; then
  exec "$BIN_PATH" "$@"
fi

mkdir -p "$CACHE_DIR"

# 3. If running inside a full lilskil checkout and Go is installed, build locally (<0.6s)
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." 2>/dev/null && pwd || true)"
if [ -n "$REPO_ROOT" ] && [ -f "$REPO_ROOT/go.mod" ] && [ -d "$REPO_ROOT/cmd/lilskil" ] && command -v go >/dev/null 2>&1; then
  TMP_BIN="$CACHE_DIR/.lilskil.tmp.$$"
  (cd "$REPO_ROOT" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/lilskil)
  mv -f "$TMP_BIN" "$BIN_PATH"
  exec "$BIN_PATH" "$@"
fi

# 4. Download prebuilt static binary from GitHub Releases (no Go/Python/Rust required)
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "error: unsupported architecture: $ARCH" >&2; exit 1 ;;
esac
EXT=""
case "$OS" in
  mingw*|msys*|cygwin*) OS="windows"; EXT=".exe" ;;
esac

ASSET="lilskil-${OS}-${ARCH}${EXT}"
URL="https://github.com/${REPO}/releases/download/v${VERSION}/${ASSET}"
TMP_BIN="$CACHE_DIR/.lilskil.dl.$$"

if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$URL" -o "$TMP_BIN"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$TMP_BIN" "$URL"
else
  echo "error: lilskil not found; install Go 1.24+ or curl to fetch v${VERSION}" >&2
  exit 1
fi
chmod +x "$TMP_BIN"
mv -f "$TMP_BIN" "$BIN_PATH"
exec "$BIN_PATH" "$@"
