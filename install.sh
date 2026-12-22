#!/usr/bin/env bash

set -e

REPO="jdjdhdh82727/dnshe-tool-go-cli"
VERSION="v1.0.0"
APP="dnshe-tool"

BASE="https://github.com/$REPO/releases/download/$VERSION"

OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS" in
    Linux)  PLATFORM="linux" ;;
    Darwin) PLATFORM="darwin" ;;
    *)
        echo "Unsupported OS: $OS"
        exit 1
        ;;
esac

case "$ARCH" in
    aarch64|arm64) ARCH="arm64" ;;
    x86_64|amd64)  ARCH="amd64" ;;
    *)
        echo "Unsupported architecture: $ARCH"
        exit 1
        ;;
esac

ASSET="$APP-$PLATFORM-$ARCH.tar.gz"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "Downloading $ASSET..."

# Download archive
if command -v wget >/dev/null 2>&1; then
    wget -q "$BASE/$ASSET" -O "$TMP/$ASSET"
else
    curl -fL "$BASE/$ASSET" -o "$TMP/$ASSET"
fi

# Download checksums
curl -fL "$BASE/SHA256SUMS.txt" -o "$TMP/SHA256SUMS.txt"

# Verify checksum
echo "Verifying SHA256..."

cd "$TMP"
grep "  $ASSET\$" SHA256SUMS.txt > checksum.txt

if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c checksum.txt
elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 -c checksum.txt
else
    echo "ERROR: sha256sum or shasum required."
    exit 1
fi

# Extract archive
echo "Extracting..."
tar -xzf "$ASSET"

BINARY="$TMP/$APP-$PLATFORM-$ARCH"

if [ ! -f "$BINARY" ]; then
    echo "ERROR: Binary not found: $BINARY"
    exit 1
fi

chmod +x "$BINARY"

# Installation directory
if [ -n "${INSTALL_DIR:-}" ]; then
    DEST="$INSTALL_DIR"
elif [ -n "${PREFIX:-}" ]; then
    DEST="$PREFIX/bin"
else
    DEST="/usr/local/bin"
fi

mkdir -p "$DEST" 2>/dev/null || true

# Install using mv, with sudo fallback
if [ -w "$DEST" ]; then
    mv "$BINARY" "$DEST/$APP"
else
    echo "Permission denied: $DEST"

    if command -v sudo >/dev/null 2>&1; then
        echo "Installing with sudo..."
        sudo mv "$BINARY" "$DEST/$APP"
    elif command -v su >/dev/null 2>&1; then
        echo "sudo not installed. Trying su..."
        su -c "mv '$BINARY' '$DEST/$APP'"
    else
        echo "No sudo or su available."
        echo "Falling back to user installation..."

        DEST="$HOME/.local/bin"
        mkdir -p "$DEST"
        mv "$BINARY" "$DEST/$APP"
    fi
fi

echo
echo "================================"
echo " DNSHE Tool installed!"
echo "================================"
echo "Location: $DEST/$APP"

"$DEST/$APP" --help
