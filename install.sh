#!/bin/sh
# brainrot installer (Linux/macOS): curl -fsSL https://raw.githubusercontent.com/fardannozami/brainrot/main/install.sh | sh
set -eu
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) echo "arsitektur tidak didukung: $(uname -m)"; exit 1 ;; esac
dir=${BRAINROT_BIN:-$HOME/.local/bin}
mkdir -p "$dir"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
archive="brainrot_${os}_${arch}.tar.gz"
base="https://github.com/fardannozami/brainrot/releases/latest/download"
curl -fsSL "$base/$archive" -o "$tmp/$archive"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"

expected=$(awk -v name="$archive" '$2 == name { print $1; exit }' "$tmp/checksums.txt")
if [ -z "$expected" ]; then
  echo "checksum tidak ditemukan untuk $archive" >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
  actual=$(shasum -a 256 "$tmp/$archive" | awk '{print $1}')
else
  echo "sha256sum atau shasum diperlukan untuk verifikasi release" >&2
  exit 1
fi
if [ "$expected" != "$actual" ]; then
  echo "checksum release tidak cocok" >&2
  exit 1
fi

tar -xzf "$tmp/$archive" -C "$tmp"
mv "$tmp/brainrot" "$dir/brainrot"
chmod +x "$dir/brainrot"
echo "brainrot terpasang di $dir/brainrot"
"$dir/brainrot" install
case ":$PATH:" in *":$dir:"*) ;; *) echo "Tambahkan $dir ke PATH supaya bisa mengetik 'brainrot'." ;; esac
