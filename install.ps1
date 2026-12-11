# brainrot installer (Windows): irm https://raw.githubusercontent.com/fardannozami/brainrot/main/install.ps1 | iex
# Versi tertentu: $env:BRAINROT_VERSION = "v0.4.0" sebelum menjalankan installer
$ErrorActionPreference = "Stop"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$dir = Join-Path $env:LOCALAPPDATA "brainrot"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$archiveName = "brainrot_windows_$arch.zip"
# Tag dicari lewat API dulu: redirect releases/latest/download di-cache GitHub dan bisa
# masih menunjuk rilis lama beberapa saat setelah rilis baru terbit.
$tag = $env:BRAINROT_VERSION
if (-not $tag) {
  try {
    $tag = (Invoke-RestMethod -Headers @{ Accept = "application/vnd.github+json" } `
      "https://api.github.com/repos/fardannozami/brainrot/releases/latest").tag_name
  } catch {
    $tag = $null
  }
}
# API GitHub dibatasi 60 request/jam per IP. Kalau habis, pakai redirect
# releases/latest/download yang tidak dihitung ke API; konsekuensinya redirect itu
# bisa masih menunjuk rilis lama beberapa saat setelah rilis baru terbit.
$base = "https://github.com/fardannozami/brainrot/releases/latest/download"
if ($tag) {
  if (-not $tag.StartsWith("v")) { $tag = "v$tag" }
  if ($tag -notmatch '^v\d+\.\d+\.\d+[0-9A-Za-z.+-]*$') {
    throw "gagal menentukan versi rilis ($tag); coba lagi atau set `$env:BRAINROT_VERSION = 'vX.Y.Z'"
  }
  $base = "https://github.com/fardannozami/brainrot/releases/download/$tag"
}
$tempRoot = Join-Path $env:TEMP ("brainrot-" + [guid]::NewGuid().ToString("N"))
$zip = Join-Path $tempRoot $archiveName
$checksums = Join-Path $tempRoot "checksums.txt"
New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
try {
  Invoke-WebRequest "$base/$archiveName" -OutFile $zip
  Invoke-WebRequest "$base/checksums.txt" -OutFile $checksums

  $line = Get-Content $checksums | Where-Object {
    $_ -match "\s\*?$([regex]::Escape($archiveName))$"
  } | Select-Object -First 1
  if (-not $line) { throw "checksum tidak ditemukan untuk $archiveName" }
  $expected = ($line -split "\s+")[0].ToLowerInvariant()
  $actual = (Get-FileHash -Algorithm SHA256 -Path $zip).Hash.ToLowerInvariant()
  if ($expected -ne $actual) { throw "checksum release tidak cocok" }

  Expand-Archive $zip -DestinationPath $dir -Force
  $shown = if ($tag) { $tag } else { "terbaru" }
  Write-Host "brainrot $shown terpasang di $dir"
} finally {
  Remove-Item $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
$path = [Environment]::GetEnvironmentVariable("Path", "User")
if (($path -split ";") -notcontains $dir) {
  [Environment]::SetEnvironmentVariable("Path", "$path;$dir", "User")
  Write-Host "$dir ditambahkan ke PATH (buka terminal baru)."
}
& (Join-Path $dir "brainrot.exe") install
