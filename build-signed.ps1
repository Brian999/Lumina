param(
  [string]$Thumbprint = "",
  [string]$PfxPath = "",
  [string]$PfxPassword = "",
  [string]$TimestampServer = "http://timestamp.digicert.com",
  [switch]$SkipBuild
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

if (-not $SkipBuild) {
  & "$root\build.ps1"
  if ($LASTEXITCODE -ne 0) { throw "build.ps1 failed" }
}

$signParams = @{ Files = @("$root\bin\Lumina.exe"); TimestampServer = $TimestampServer }
if ($PfxPath) {
  $signParams.PfxPath = $PfxPath
  $signParams.PfxPassword = $PfxPassword
} elseif ($Thumbprint) {
  $signParams.Thumbprint = $Thumbprint
} else {
  $signParams.Auto = $true
}

Write-Host "Signing bin\Lumina.exe..." -ForegroundColor Cyan
& "$root\sign.ps1" @signParams

Write-Host "Building installer with signed application..." -ForegroundColor Cyan
& "$root\build-installer.ps1"
if ($LASTEXITCODE -ne 0) { throw "build-installer.ps1 failed" }

$setupParams = @{ Files = @("$root\dist\Lumina-Setup.exe"); TimestampServer = $TimestampServer }
if ($PfxPath) {
  $setupParams.PfxPath = $PfxPath
  $setupParams.PfxPassword = $PfxPassword
} elseif ($Thumbprint) {
  $setupParams.Thumbprint = $Thumbprint
} else {
  $setupParams.Auto = $true
}
Write-Host "Signing dist\Lumina-Setup.exe..." -ForegroundColor Cyan
& "$root\sign.ps1" @setupParams

foreach ($f in @("$root\bin\Lumina.exe", "$root\dist\Lumina-Setup.exe")) {
  $sig = Get-AuthenticodeSignature $f
  Write-Host ("{0}: Status={1} Subject={2} Thumbprint={3}" -f (Split-Path -Leaf $f), $sig.Status, $sig.SignerCertificate.Subject, $sig.SignerCertificate.Thumbprint)
}
Write-Host "Signed build complete." -ForegroundColor Green
