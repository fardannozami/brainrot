# brainrot installer (Windows): irm https://raw.githubusercontent.com/fardannozami/brainrot/main/install.ps1 | iex
$ErrorActionPreference = "Stop"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$dir = Join-Path $env:LOCALAPPDATA "brainrot"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$zip = Join-Path $env:TEMP "brainrot.zip"
Invoke-WebRequest "https://github.com/fardannozami/brainrot/releases/latest/download/brainrot_windows_$arch.zip" -OutFile $zip
Expand-Archive $zip -DestinationPath $dir -Force
Remove-Item $zip
$path = [Environment]::GetEnvironmentVariable("Path", "User")
if (($path -split ";") -notcontains $dir) {
  [Environment]::SetEnvironmentVariable("Path", "$path;$dir", "User")
  Write-Host "$dir ditambahkan ke PATH (buka terminal baru)."
}
& (Join-Path $dir "brainrot.exe") install
