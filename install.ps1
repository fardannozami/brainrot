# brainrot installer (Windows): irm https://raw.githubusercontent.com/fardannozami/brainrot/main/install.ps1 | iex
$ErrorActionPreference = "Stop"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$dir = Join-Path $env:LOCALAPPDATA "brainrot"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$archiveName = "brainrot_windows_$arch.zip"
$base = "https://github.com/fardannozami/brainrot/releases/latest/download"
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
} finally {
  Remove-Item $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
$path = [Environment]::GetEnvironmentVariable("Path", "User")
if (($path -split ";") -notcontains $dir) {
  [Environment]::SetEnvironmentVariable("Path", "$path;$dir", "User")
  Write-Host "$dir ditambahkan ke PATH (buka terminal baru)."
}
& (Join-Path $dir "brainrot.exe") install
