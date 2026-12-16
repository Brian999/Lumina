param(
  [Parameter(Mandatory = $true, Position = 0)]
  [string[]]$Files,
  [string]$Thumbprint = "",
  [string]$PfxPath = "",
  [string]$PfxPassword = "",
  [string]$TimestampServer = "http://timestamp.digicert.com",
  [switch]$Auto
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path

function Find-SignTool {
  $cmd = Get-Command signtool.exe -ErrorAction SilentlyContinue
  if ($cmd) { return $cmd.Source }
  foreach ($kit in @("C:\Program Files (x86)\Windows Kits\10\bin", "C:\Program Files\Windows Kits\10\bin")) {
    if (Test-Path $kit) {
      $hit = Get-ChildItem $kit -Recurse -Filter signtool.exe -ErrorAction SilentlyContinue |
        Where-Object { $_.FullName -match "\\x64\\signtool\.exe$" } |
        Sort-Object FullName -Descending |
        Select-Object -First 1
      if ($hit) { return $hit.FullName }
    }
  }
  return $null
}

function Find-CodeSigningCert {
  param([string]$WantedThumbprint)
  $stores = @("Cert:\CurrentUser\My", "Cert:\LocalMachine\My")
  foreach ($store in $stores) {
    if ($WantedThumbprint) {
      $hit = Get-ChildItem $store -CodeSigningCert -ErrorAction SilentlyContinue |
        Where-Object { $_.Thumbprint -eq $WantedThumbprint -and $_.HasPrivateKey -and $_.NotAfter -gt (Get-Date) } |
        Select-Object -First 1
      if ($hit) { return @{ Cert = $hit; Store = $store } }
    } elseif ($Auto) {
      $hit = Get-ChildItem $store -CodeSigningCert -ErrorAction SilentlyContinue |
        Where-Object { $_.HasPrivateKey -and $_.NotAfter -gt (Get-Date) } |
        Sort-Object NotAfter -Descending |
        Select-Object -First 1
      if ($hit) { return @{ Cert = $hit; Store = $store } }
    }
  }
  return $null
}

$signtool = Find-SignTool
$resolved = @()
foreach ($f in $Files) {
  if (-not (Test-Path $f)) { throw "File not found: $f" }
  $resolved += (Resolve-Path $f).Path
}

function Assert-Signature {
  param([string]$File)
  $sig = Get-AuthenticodeSignature -FilePath $File
  if (-not $sig.SignerCertificate) { throw "No signature found on $File" }
  if ($sig.Status -in @("HashMismatch", "NotSigned", "Incompatible", "NotSupportedFileFormat")) {
    throw "Signature verification failed for ${File}: $($sig.Status) - $($sig.StatusMessage)"
  }
  Write-Host "Verified ${File} -> $($sig.Status)" -ForegroundColor Green
}

$importedCert = $null
try {
  if ($PfxPath) {
    if (-not (Test-Path $PfxPath)) { throw "PFX not found: $PfxPath" }
    if ($signtool) {
      foreach ($file in $resolved) {
        $args = @("sign", "/f", $PfxPath, "/fd", "SHA256")
        if ($PfxPassword) { $args += @("/p", $PfxPassword) }
        if ($TimestampServer) { $args += @("/tr", $TimestampServer, "/td", "SHA256") }
        $args += $file
        & $signtool @args
        if ($LASTEXITCODE -ne 0) { throw "signtool failed with exit code $LASTEXITCODE for $file" }
      }
      foreach ($file in $resolved) { Assert-Signature $file }
    } else {
      $sec = ConvertTo-SecureString $PfxPassword -AsPlainText -Force
      $importedCert = Import-PfxCertificate -FilePath $PfxPath -CertStoreLocation "Cert:\CurrentUser\My" -Password $sec -Exportable:$false
      $store = "Cert:\CurrentUser\My"
      $cert = $importedCert
      foreach ($file in $resolved) {
        $r = Set-AuthenticodeSignature -FilePath $file -Certificate $cert -HashAlgorithm SHA256 -TimestampServer $TimestampServer -ErrorAction Stop
        if (-not $r.SignerCertificate) { throw "Signing failed for $file" }
        Assert-Signature $file
      }
    }
  } else {
    $found = Find-CodeSigningCert -WantedThumbprint $Thumbprint
    if (-not $found) {
      throw "No valid code-signing certificate with private key was found. Create/install one first, pass -Thumbprint, or pass -PfxPath."
    }
    $cert = $found.Cert
    $store = $found.Store
    Write-Host "Using certificate: $($cert.Subject) [$($cert.Thumbprint)]" -ForegroundColor Cyan
    if ($signtool) {
      foreach ($file in $resolved) {
        $args = @("sign", "/fd", "SHA256")
        if ($store -like "*LocalMachine*") { $args += "/sm" }
        $args += @("/sha1", $cert.Thumbprint)
        if ($TimestampServer) { $args += @("/tr", $TimestampServer, "/td", "SHA256") }
        $args += $file
        & $signtool @args
        if ($LASTEXITCODE -ne 0) { throw "signtool failed with exit code $LASTEXITCODE for $file" }
      }
      foreach ($file in $resolved) { Assert-Signature $file }
    } else {
      foreach ($file in $resolved) {
        try {
          $r = Set-AuthenticodeSignature -FilePath $file -Certificate $cert -HashAlgorithm SHA256 -TimestampServer $TimestampServer -ErrorAction Stop
        } catch {
          Write-Warning "Timestamp server unavailable, signing without timestamp: $($_.Exception.Message)"
          $r = Set-AuthenticodeSignature -FilePath $file -Certificate $cert -HashAlgorithm SHA256 -ErrorAction Stop
        }
        if (-not $r.SignerCertificate) { throw "Signing failed for $file" }
        Assert-Signature $file
      }
    }
  }
} finally {
  if ($importedCert) {
    Remove-Item "Cert:\CurrentUser\My\$($importedCert.Thumbprint)" -Force -ErrorAction SilentlyContinue
  }
}
