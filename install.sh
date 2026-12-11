#!/bin/sh
# brainrot installer (Linux/macOS): curl -fsSL https://raw.githubusercontent.com/fardannozami/brainrot/main/install.sh | sh
# Versi tertentu: BRAINROT_VERSION=v0.4.0 sh install.sh
set -eu
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) echo "arsitektur tidak didukung: $(uname -m)"; exit 1 ;; esac
dir=${BRAINROT_BIN:-$HOME/.local/bin}
mkdir -p "$dir"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
archive="brainrot_${os}_${arch}.tar.gz"
# Tag dicari lewat API dulu: redirect releases/latest/download di-cache GitHub dan bisa
# masih menunjuk rilis lama beberapa saat setelah rilis baru terbit.
tag=${BRAINROT_VERSION:-}
if [ -z "$tag" ]; then
  tag=$(curl -fsSL -H "Accept: application/vnd.github+json" https://api.github.com/repos/fardannozami/brainrot/releases/latest |
    sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
fi
# API GitHub dibatasi 60 request/jam per IP. Kalau habis, pakai redirect
# releases/latest/download yang tidak dihitung ke API; konsekuensinya redirect itu
# bisa masih menunjuk rilis lama beberapa saat setelah rilis baru terbit.
if [ -n "$tag" ]; then
  case $tag in v*) ;; ?*) tag="v$tag" ;; esac
  case $tag in
    v[0-9]*.[0-9]*.[0-9]*) ;;
    *) echo "gagal menentukan versi rilis (${tag:-kosong}); coba lagi atau set BRAINROT_VERSION=vX.Y.Z" >&2; exit 1 ;;
  esac
  case $tag in *[!0-9A-Za-z.+-]*) echo "versi tidak valid: $tag" >&2; exit 1 ;; esac
  base="https://github.com/fardannozami/brainrot/releases/download/$tag"
else
  base="https://github.com/fardannozami/brainrot/releases/latest/download"
fi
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
echo "brainrot ${tag:-terbaru} terpasang di $dir/brainrot"
"$dir/brainrot" install
case ":$PATH:" in *":$dir:"*) ;; *) echo "Tambahkan $dir ke PATH supaya bisa mengetik 'brainrot'." ;; esac
