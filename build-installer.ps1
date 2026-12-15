$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root
$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $go) { $go = "D:\Local\go\bin\go.exe" }
if (-not (Test-Path $go)) { $go = "C:\Program Files\Go\bin\go.exe" }
if (-not (Test-Path "bin\Lumina.exe")) { throw "bin\Lumina.exe not found. Run build.ps1 first." }
Copy-Item "bin\Lumina.exe" "installer\Lumina.exe" -Force
Copy-Item "app.ico" "installer\app.ico" -Force
try {
  if (Get-Command rsrc -ErrorAction SilentlyContinue) {
    rsrc -ico "installer\app.ico" -arch amd64 -o "installer\rsrc.syso"
  } else {
    & $go run github.com/akavel/rsrc@latest -ico "installer\app.ico" -arch amd64 -o "installer\rsrc.syso"
  }
} catch {
  Write-Warning "Could not embed installer icon: $($_.Exception.Message)"
}
New-Item -ItemType Directory -Force dist | Out-Null
Push-Location installer
try {
  & $go build -tags windowsgui -ldflags "-H windowsgui -s -w" -o "..\dist\Lumina-Setup.exe" .
  if ($LASTEXITCODE -ne 0) { throw "installer build failed" }
} finally {
  Pop-Location
}
Remove-Item "installer\Lumina.exe" -Force -ErrorAction SilentlyContinue
Remove-Item "installer\app.ico" -Force -ErrorAction SilentlyContinue
Write-Host "Built dist\Lumina-Setup.exe" -ForegroundColor Green
