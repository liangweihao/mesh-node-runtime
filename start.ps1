#Requires -Version 5.1
<#
.SYNOPSIS
  One-click start mesh-node (env / Tailscale advertise / port / build)
#>
[CmdletBinding()]
param(
    [ValidateSet('both', 'registry', 'worker')]
    [string]$Role = 'both',
    [string]$Name = 'home-server',
    [int]$Port = 9700,
    [string]$Bind = '0.0.0.0',
    [string]$Registry = '',
    [string]$AdvertiseHost = '',
    [switch]$NoBuild,
    [switch]$Background
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $Root

function Write-Step([string]$msg) { Write-Host "[mesh-node] $msg" -ForegroundColor Cyan }

# --- Resource root (E:\Resource) + junction ---
if (-not $env:MESH_NODE_RESOURCE_DIR) {
    $env:MESH_NODE_RESOURCE_DIR = 'E:\Resource'
}
Write-Step "Resource root = $($env:MESH_NODE_RESOURCE_DIR)"
& (Join-Path $Root 'scripts\link-resources.ps1') -ResourceRoot $env:MESH_NODE_RESOURCE_DIR

# --- Go PATH ---
$goCandidates = @(
    (Join-Path $env:ProgramFiles 'Go\bin'),
    (Join-Path ${env:ProgramFiles(x86)} 'Go\bin')
)
foreach ($dir in $goCandidates) {
    if ((Test-Path (Join-Path $dir 'go.exe')) -and ($env:Path -notlike "*$dir*")) {
        $env:Path = "$dir;$env:Path"
        Write-Step "PATH += $dir"
    }
}
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "go.exe not found. Install Go from https://go.dev/dl/"
}
if (-not $env:GOPROXY) {
    $env:GOPROXY = 'https://goproxy.cn,direct'
}

function Get-TailscaleAdvertiseHost {
    $ts = $null
    $tsPath = Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe'
    if (Test-Path $tsPath) { $ts = $tsPath }
    elseif (Get-Command tailscale -ErrorAction SilentlyContinue) {
        $ts = (Get-Command tailscale).Source
    }
    if (-not $ts) { return $null }

    $ip = (& $ts ip -4 2>$null | Select-Object -First 1)
    if ($ip) { $ip = "$ip".Trim() }

    $magic = $null
    $dnsOut = & $ts status --json 2>$null
    if ($dnsOut) {
        try {
            $j = $dnsOut | ConvertFrom-Json
            if ($j.Self.DNSName) {
                $magic = ($j.Self.DNSName).TrimEnd('.')
            }
        } catch {}
    }
    if ($magic) { return $magic }
    if ($ip) { return $ip }
    return $null
}

if (-not $AdvertiseHost) {
    if ($env:MESH_NODE_ADVERTISE_HOST) {
        $AdvertiseHost = $env:MESH_NODE_ADVERTISE_HOST
    } else {
        $AdvertiseHost = Get-TailscaleAdvertiseHost
        if ($AdvertiseHost) {
            Write-Step "Tailscale advertise = $AdvertiseHost"
        } else {
            $AdvertiseHost = $env:COMPUTERNAME
            Write-Step "No Tailscale CLI, advertise = $AdvertiseHost"
        }
    }
}
$env:MESH_NODE_ADVERTISE_HOST = $AdvertiseHost

Get-Process -Name 'mesh-node' -ErrorAction SilentlyContinue | ForEach-Object {
    Write-Step "Stopping old process PID=$($_.Id)"
    Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
}
Start-Sleep -Milliseconds 400

function Test-PortFree([int]$p) {
    try {
        $l = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Any, $p)
        $l.Start()
        $l.Stop()
        return $true
    } catch {
        return $false
    }
}

function Get-PortOwnerPid([int]$p) {
    $line = netstat -ano | Select-String -Pattern "LISTENING" | Select-String -Pattern ":$p\s" | Select-Object -First 1
    if (-not $line) { return $null }
    if ($line.Line -match '\s(\d+)\s*$') { return [int]$Matches[1] }
    return $null
}

$chosenPort = $null
for ($i = 0; $i -lt 5; $i++) {
    $candidate = $Port + $i
    if (Test-PortFree $candidate) {
        $chosenPort = $candidate
        break
    }
    $owner = Get-PortOwnerPid $candidate
    if ($owner) {
        $proc = Get-Process -Id $owner -ErrorAction SilentlyContinue
        if ($proc -and $proc.ProcessName -eq 'mesh-node') {
            Write-Step "Port $candidate held by old mesh-node PID=$owner, killing"
            Stop-Process -Id $owner -Force -ErrorAction SilentlyContinue
            Start-Sleep -Milliseconds 400
            if (Test-PortFree $candidate) {
                $chosenPort = $candidate
                break
            }
        } else {
            $pname = if ($proc) { $proc.ProcessName } else { 'unknown' }
            Write-Step "Port $candidate busy (PID=$owner, $pname), try next"
        }
    } else {
        Write-Step "Port $candidate busy, try next"
    }
}
if (-not $chosenPort) {
    throw "Ports 9700..9704 unavailable. Free a port and retry."
}
if ($chosenPort -ne $Port) {
    Write-Step "Using fallback port $chosenPort"
}

$exe = Join-Path $Root 'bin\mesh-node.exe'
New-Item -ItemType Directory -Force -Path (Join-Path $Root 'bin') | Out-Null
$needBuild = -not (Test-Path $exe)
if (-not $NoBuild) {
    if (-not $needBuild) {
        $exeTime = (Get-Item $exe).LastWriteTimeUtc
        $srcNewer = Get-ChildItem -Path (Join-Path $Root 'cmd'), (Join-Path $Root 'internal') -Recurse -File -Filter '*.go' |
            Where-Object { $_.LastWriteTimeUtc -gt $exeTime } |
            Select-Object -First 1
        if ($srcNewer) { $needBuild = $true }
        $mod = Get-Item (Join-Path $Root 'go.mod') -ErrorAction SilentlyContinue
        if ($mod -and $mod.LastWriteTimeUtc -gt $exeTime) { $needBuild = $true }
    }
    if ($needBuild) {
        Write-Step "Building bin\mesh-node.exe ..."
        & go build -o $exe .\cmd\mesh-node
        if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    } else {
        Write-Step "Binary up to date, skip build"
    }
} elseif (-not (Test-Path $exe)) {
    throw "Missing $exe and -NoBuild was set"
}

$argList = @(
    '--role', $Role,
    '--bind', $Bind,
    '--port', "$chosenPort",
    '--name', $Name,
    '--advertise-host', $AdvertiseHost,
    '--resource-dir', $env:MESH_NODE_RESOURCE_DIR
)
if ($Registry) { $argList += @('--registry', $Registry) }

Write-Step "Starting: $exe $($argList -join ' ')"
Write-Host "  health: http://127.0.0.1:$chosenPort/health"
Write-Host "  remote: http://${AdvertiseHost}:$chosenPort/health"

if ($Background) {
    Start-Process -FilePath $exe -ArgumentList $argList -WorkingDirectory $Root -WindowStyle Hidden
    Start-Sleep -Seconds 1
    try {
        $h = Invoke-RestMethod -Uri "http://127.0.0.1:$chosenPort/health" -TimeoutSec 3
        Write-Step "Ready ok=$($h.ok) nodeId=$($h.nodeId) port=$($h.port)"
    } catch {
        Write-Warning "Process started but health check failed: $_"
    }
} else {
    & $exe @argList
}