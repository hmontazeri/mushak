#!/bin/sh
set -eu

# Install the latest Mushak release.
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/hmontazeri/mushak/main/install.sh | sh

OWNER="hmontazeri"
REPO="mushak"
BINARY="mushak"
INSTALL_DIR="/usr/local/bin"

fail() {
  echo "Error: $*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || fail "required command not found: $1"
}

need_cmd curl
need_cmd tar
need_cmd uname
need_cmd mktemp

OS_TITLE=$(uname -s)
case "$OS_TITLE" in
  Linux|Darwin) ;;
  *) fail "unsupported operating system: $OS_TITLE" ;;
esac

MACHINE=$(uname -m)
case "$MACHINE" in
  x86_64|amd64) ARCH="x86_64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) fail "unsupported architecture: $MACHINE" ;;
esac

VERSION=$(curl -fsSL "https://api.github.com/repos/$OWNER/$REPO/releases/latest" | \
  sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
[ -n "$VERSION" ] || fail "could not determine latest release version"

ASSET_NAME="${BINARY}_${OS_TITLE}_${ARCH}.tar.gz"
DOWNLOAD_URL="https://github.com/$OWNER/$REPO/releases/download/$VERSION/$ASSET_NAME"
CHECKSUMS_URL="https://github.com/$OWNER/$REPO/releases/download/$VERSION/checksums.txt"

TMP_DIR=$(mktemp -d)
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT INT TERM

echo "Downloading Mushak $VERSION ($OS_TITLE/$ARCH)..."
curl -fsSL "$DOWNLOAD_URL" -o "$TMP_DIR/$ASSET_NAME"

# Verify checksum when checksums.txt is available
if curl -fsSL "$CHECKSUMS_URL" -o "$TMP_DIR/checksums.txt"; then
  EXPECTED=$(grep " $ASSET_NAME\$" "$TMP_DIR/checksums.txt" | awk '{print $1}' | head -n 1 || true)
  if [ -n "$EXPECTED" ]; then
    if command -v sha256sum >/dev/null 2>&1; then
      ACTUAL=$(sha256sum "$TMP_DIR/$ASSET_NAME" | awk '{print $1}')
    elif command -v shasum >/dev/null 2>&1; then
      ACTUAL=$(shasum -a 256 "$TMP_DIR/$ASSET_NAME" | awk '{print $1}')
    else
      ACTUAL=""
      echo "Warning: no sha256 tool found, skipping checksum verification" >&2
    fi
    if [ -n "$ACTUAL" ] && [ "$ACTUAL" != "$EXPECTED" ]; then
      fail "checksum verification failed for $ASSET_NAME"
    fi
  fi
else
  echo "Warning: checksums.txt not available, skipping checksum verification" >&2
fi

echo "Extracting..."
tar -xzf "$TMP_DIR/$ASSET_NAME" -C "$TMP_DIR"
[ -f "$TMP_DIR/$BINARY" ] || fail "archive did not contain $BINARY"

echo "Installing to $INSTALL_DIR..."
if [ -w "$INSTALL_DIR" ]; then
  mv "$TMP_DIR/$BINARY" "$INSTALL_DIR/$BINARY"
else
  sudo mv "$TMP_DIR/$BINARY" "$INSTALL_DIR/$BINARY"
fi
chmod +x "$INSTALL_DIR/$BINARY"

echo "Mushak $VERSION installed successfully!"
