#!/bin/sh
# brainrot installer (Linux/macOS): curl -fsSL https://raw.githubusercontent.com/fardannozami/brainrot/main/install.sh | sh
set -eu
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) echo "arsitektur tidak didukung: $(uname -m)"; exit 1 ;; esac
dir=${BRAINROT_BIN:-$HOME/.local/bin}
mkdir -p "$dir"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL "https://github.com/fardannozami/brainrot/releases/latest/download/brainrot_${os}_${arch}.tar.gz" | tar -xz -C "$tmp"
mv "$tmp/brainrot" "$dir/brainrot"
chmod +x "$dir/brainrot"
echo "brainrot terpasang di $dir/brainrot"
"$dir/brainrot" install
case ":$PATH:" in *":$dir:"*) ;; *) echo "Tambahkan $dir ke PATH supaya bisa mengetik 'brainrot'." ;; esac
