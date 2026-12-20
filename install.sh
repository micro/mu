#!/bin/sh
# Micro installer — downloads and runs Micro with one command.
# Usage: curl -fsSL https://micro.mu/install.sh | sh
set -e

REPO="micro/mu"
INSTALL_DIR="${MU_INSTALL_DIR:-$HOME/.mu}"
BIN_DIR="${MU_BIN_DIR:-$HOME/.local/bin}"

# Detect OS and architecture
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

echo "Installing Micro for ${OS}/${ARCH}..."

# Install the same published version whether or not Go is available.
case "$OS" in
  linux|darwin) ;;
  *) echo "Unsupported operating system: $OS (use WSL2 on Windows)"; exit 1 ;;
esac
LATEST=$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | head -1 | cut -d'"' -f4)
if ! printf '%s\n' "$LATEST" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "Could not find a published Micro release. Try again later."
  exit 1
fi
URL="https://github.com/${REPO}/releases/download/${LATEST}/mu-${OS}-${ARCH}"
mkdir -p "$BIN_DIR"
# Download alongside the destination, then rename atomically. A failed update
# must leave the existing executable intact.
DOWNLOAD=$(mktemp "$BIN_DIR/.mu-download.XXXXXX")
trap 'rm -f "$DOWNLOAD"' EXIT
trap 'exit 1' HUP INT TERM
echo "Downloading Micro ${LATEST}..."
if ! curl -fsSL "$URL" -o "$DOWNLOAD" || [ ! -s "$DOWNLOAD" ]; then
  echo "Could not download ${LATEST} for ${OS}/${ARCH}. Your existing installation is unchanged."
  echo "  ${URL}"
  exit 1
fi
chmod +x "$DOWNLOAD"
mv -f "$DOWNLOAD" "$BIN_DIR/mu"
trap - EXIT HUP INT TERM

# Create data directory
mkdir -p "$INSTALL_DIR"

# Add to PATH if needed
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *)
    SHELL_NAME=$(basename "$SHELL")
    case "$SHELL_NAME" in
      zsh)  RC="$HOME/.zshrc" ;;
      bash) RC="$HOME/.bashrc" ;;
      *)    RC="" ;;
    esac
    if [ -n "$RC" ] && ! grep -q "$BIN_DIR" "$RC" 2>/dev/null; then
      echo "export PATH=\"$BIN_DIR:\$PATH\"" >> "$RC"
      echo "Added $BIN_DIR to PATH in $RC"
    fi
    export PATH="$BIN_DIR:$PATH"
    ;;
esac

echo ""
echo "✓ Micro installed to $BIN_DIR/mu"
echo ""
echo "Quick start:"
echo ""
echo "  mu --serve"
echo "  # then open http://localhost:8080 — Micro walks you through"
echo "  # creating an admin account and picking an AI provider."
echo ""
echo "  # Prefer the terminal? Configure the provider first:"
echo "  mu setup"
echo ""
