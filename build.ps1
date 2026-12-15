param(
  [string]$Output = "bin\Lumina.exe"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$go = $null
$cmd = Get-Command go -ErrorAction SilentlyContinue
if ($cmd) { $go = $cmd.Source }
elseif (Test-Path "D:\Local\go\bin\go.exe") { $go = "D:\Local\go\bin\go.exe" }
elseif (Test-Path "C:\Program Files\Go\bin\go.exe") { $go = "C:\Program Files\Go\bin\go.exe" }
if (-not $go) { throw "Go toolchain not found. Install Go 1.22+ or add it to PATH." }

if (-not (Test-Path "assets\ffmpeg.exe.gz") -or -not (Test-Path "assets\ffprobe.exe.gz")) {
  foreach ($name in @("ffmpeg", "ffprobe")) {
    $raw = "assets\$name.exe"
    $gz = "assets\$name.exe.gz"
    if (-not (Test-Path $gz)) {
      if (-not (Test-Path $raw)) {
        throw "assets\$name.exe.gz is missing (and no raw assets\$name.exe to compress). They are embedded into Lumina.exe at build time."
      }
      $in = [IO.File]::OpenRead((Join-Path $root $raw))
      $out = [IO.File]::Create((Join-Path $root $gz))
      $g = New-Object IO.Compression.GZipStream($out, [IO.Compression.CompressionLevel]::Optimal)
      $in.CopyTo($g)
      $g.Dispose(); $out.Dispose(); $in.Dispose()
    }
  }
}

$buildDate = Get-Date -Format "yyyy-MM-dd"
& $go build -tags desktop,production -ldflags "-H windowsgui -s -w -X prismplayer/internal/config.AppBuildDate=$buildDate" -o $Output .
if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }

Write-Host "Built $Output" -ForegroundColor Green

