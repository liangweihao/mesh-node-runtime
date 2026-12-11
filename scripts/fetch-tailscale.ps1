#Requires -Version 5.1
<#
.SYNOPSIS
  Download official Tailscale installers into third_party/tailscale/packages/.
#>
param(
    [ValidateSet('all', 'windows', 'macos', 'android')]
    [string]$Platform = 'all',
    [switch]$UseLatest,
    [switch]$Force
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$Vendor = Join-Path $Root 'third_party\tailscale'
$ManifestPath = Join-Path $Vendor 'manifest.json'
$OutDir = Join-Path $Vendor 'packages'
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

if (-not (Test-Path $ManifestPath)) { throw "missing manifest: $ManifestPath" }
$manifest = Get-Content $ManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json

Write-Host "[tailscale] track=$($manifest.track) pinned=$($manifest.pinned_version) -> $OutDir" -ForegroundColor Cyan
Write-Host "[tailscale] Terms: $($manifest.terms)" -ForegroundColor DarkYellow

$wanted = @($manifest.packages)
if ($Platform -ne 'all') {
    $wanted = @($wanted | Where-Object { $_.platform -eq $Platform })
}
if ($wanted.Count -eq 0) { throw "no packages matched platform=$Platform" }

function Get-RemoteLength([string]$url) {
    try {
        $r = Invoke-WebRequest -Uri $url -Method Head -UseBasicParsing -TimeoutSec 30
        $len = $r.Headers['Content-Length']
        if ($len) { return [long]$len }
    } catch {}
    return $null
}

foreach ($pkg in $wanted) {
    $url = if ($UseLatest -and $pkg.latest_alias) { [string]$pkg.latest_alias } else { [string]$pkg.url }
    $dest = Join-Path $OutDir ([string]$pkg.file)
    $remoteLen = Get-RemoteLength $url

    if ((Test-Path $dest) -and -not $Force) {
        $localLen = (Get-Item $dest).Length
        if ($remoteLen -and $localLen -eq $remoteLen) {
            Write-Host ("[tailscale] skip {0} (already {1:N1} MB)" -f $pkg.file, ($localLen / 1MB)) -ForegroundColor DarkGreen
            continue
        }
    }

    Write-Host ("[tailscale] download {0}" -f $pkg.id) -ForegroundColor Cyan
    Write-Host ("  {0}" -f $url)
    $tmp = "$dest.partial"
    try {
        Invoke-WebRequest -Uri $url -OutFile $tmp -UseBasicParsing -TimeoutSec 600
        if ($remoteLen) {
            $got = (Get-Item $tmp).Length
            if ($got -ne $remoteLen) {
                throw "size mismatch for $($pkg.file): got $got expected $remoteLen"
            }
        }
        Move-Item -Force -Path $tmp -Destination $dest
        $mb = [math]::Round((Get-Item $dest).Length / 1MB, 1)
        Write-Host ("  ok -> {0} ({1} MB)" -f $dest, $mb) -ForegroundColor Green
    } catch {
        Remove-Item -Force $tmp -ErrorAction SilentlyContinue
        throw
    }
}

Write-Host '[tailscale] done' -ForegroundColor Green
Write-Host "  packages: $OutDir"
Write-Host "  download page: $($manifest.download_page)"
