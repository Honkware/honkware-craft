#!/usr/bin/env bash
set -euo pipefail

VERSION="4.1.0"
REPO="Honkware/lilskil"
CACHE_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/lilskil/bin"
BIN_PATH="$CACHE_DIR/lilskil-${VERSION}"

# 1. Prefer lilskil already on PATH when version matches (or when LILSKIL_USE_PATH=1)
if command -v lilskil >/dev/null 2>&1; then
  if [ "${LILSKIL_USE_PATH:-0}" = "1" ]; then
    exec lilskil "$@"
  fi
  PATH_VER="$(lilskil --version 2>/dev/null || true)"
  if [ "$PATH_VER" = "lilskil ${VERSION}" ]; then
    exec lilskil "$@"
  fi
fi

# 2. Prefer cached versioned binary
if [ -x "$BIN_PATH" ]; then
  exec "$BIN_PATH" "$@"
fi

mkdir -p "$CACHE_DIR"

# 3. Build locally inside a full lilskil checkout when Go is available (<1s)
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." 2>/dev/null && pwd || true)"
if [ -n "$REPO_ROOT" ] && [ -f "$REPO_ROOT/go.mod" ] && [ -d "$REPO_ROOT/cmd/lilskil" ] && command -v go >/dev/null 2>&1; then
  TMP_BIN="$CACHE_DIR/.lilskil.tmp.$$"
  (cd "$REPO_ROOT" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/lilskil)
  mv -f "$TMP_BIN" "$BIN_PATH"
  exec "$BIN_PATH" "$@"
fi

# 4. Download prebuilt static binary from GitHub Releases
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) ARCH="unknown" ;;
esac
EXT=""
case "$OS" in
  mingw*|msys*|cygwin*) OS="windows"; EXT=".exe" ;;
esac

TMP_BIN="$CACHE_DIR/.lilskil.dl.$$"
DOWNLOADED=0
if [ "$ARCH" != "unknown" ]; then
  ASSET="lilskil-${OS}-${ARCH}${EXT}"
  URL="https://github.com/${REPO}/releases/download/v${VERSION}/${ASSET}"
  if command -v curl >/dev/null 2>&1; then
    if curl -fsSL "$URL" -o "$TMP_BIN" 2>/dev/null; then
      DOWNLOADED=1
    fi
  elif command -v wget >/dev/null 2>&1; then
    if wget -qO "$TMP_BIN" "$URL" 2>/dev/null; then
      DOWNLOADED=1
    fi
  fi
fi

if [ "$DOWNLOADED" = "1" ]; then
  chmod +x "$TMP_BIN"
  mv -f "$TMP_BIN" "$BIN_PATH"
  exec "$BIN_PATH" "$@"
fi
rm -f "$TMP_BIN"

# 5. Fallback to `go install` when release artifact is unavailable and Go is present
if command -v go >/dev/null 2>&1; then
  if GOBIN="$CACHE_DIR" CGO_ENABLED=0 go install "github.com/${REPO}/cmd/lilskil@v${VERSION}" 2>/dev/null \
    || GOBIN="$CACHE_DIR" CGO_ENABLED=0 go install "github.com/${REPO}/cmd/lilskil@main" 2>/dev/null; then
    if [ -x "$CACHE_DIR/lilskil${EXT}" ]; then
      mv -f "$CACHE_DIR/lilskil${EXT}" "$BIN_PATH"
      exec "$BIN_PATH" "$@"
    fi
  fi
fi

echo "error: could not obtain lilskil v${VERSION}. Install with:" >&2
echo "  go install github.com/${REPO}/cmd/lilskil@v${VERSION}" >&2
echo "or download from https://github.com/${REPO}/releases/tag/v${VERSION}" >&2
exit 1
