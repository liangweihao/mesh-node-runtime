#Requires -Version 5.1
<#
.SYNOPSIS
  One-click start mesh-node (env / Tailscale advertise / port / build / host gist)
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
    [switch]$Background,
    [switch]$SkipGist,
    [switch]$SkipTailscaleCheck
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

function Get-TailscaleCli {
    $tsPath = Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe'
    if (Test-Path $tsPath) { return $tsPath }
    $cmd = Get-Command tailscale -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    return $null
}

function Get-HostIdentity {
    $info = [ordered]@{
        HostName      = $env:COMPUTERNAME
        TailscaleDns  = ''
        TailscaleIp   = ''
        AdvertiseHost = ''
        CliPath       = ''
        Installed     = $false
        LoggedIn      = $false
    }
    $ts = Get-TailscaleCli
    if ($ts) {
        $info.CliPath = $ts
        $info.Installed = $true
        try {
            $j = & $ts status --json 2>$null | ConvertFrom-Json
            if ($j.Self.HostName) { $info.HostName = "$($j.Self.HostName)" }
            if ($j.Self.DNSName) { $info.TailscaleDns = ("$($j.Self.DNSName)").TrimEnd('.') }
            if ($j.Self.TailscaleIPs -and $j.Self.TailscaleIPs.Count -gt 0) {
                $info.TailscaleIp = "$($j.Self.TailscaleIPs[0])"
            }
            # BackendState: Running when logged in; NeedsLogin / Stopped / NoState otherwise
            $state = "$($j.BackendState)"
            if ($info.TailscaleIp -or $state -eq 'Running') { $info.LoggedIn = $true }
        } catch {}
        if (-not $info.TailscaleIp) {
            $ip = (& $ts ip -4 2>$null | Select-Object -First 1)
            if ($ip) {
                $info.TailscaleIp = "$ip".Trim()
                $info.LoggedIn = $true
            }
        }
    }
    if ($info.TailscaleDns) { $info.AdvertiseHost = $info.TailscaleDns }
    elseif ($info.TailscaleIp) { $info.AdvertiseHost = $info.TailscaleIp }
    else { $info.AdvertiseHost = $info.HostName }
    return [pscustomobject]$info
}

function Test-CanPrompt {
    try {
        if ([Console]::IsInputRedirected) { return $false }
        if ($env:CI -or $env:MESH_NODE_NONINTERACTIVE) { return $false }
        return $true
    } catch { return $false }
}

function Get-LocalTailscaleInstaller {
    $pkgDir = Join-Path $Root 'third_party\tailscale\packages'
    if (-not (Test-Path $pkgDir)) { return $null }
    $msi = Get-ChildItem $pkgDir -Filter 'tailscale-setup-*-amd64.msi' -ErrorAction SilentlyContinue |
        Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if ($msi) { return $msi.FullName }
    $exe = Get-ChildItem $pkgDir -Filter 'tailscale-setup-*.exe' -ErrorAction SilentlyContinue |
        Where-Object { $_.Name -notlike '*-full-*' } |
        Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if ($exe) { return $exe.FullName }
    return $null
}

function Assert-TailscaleReady {
    param([pscustomobject]$Info)
    if ($SkipTailscaleCheck) {
        Write-Step 'Skip Tailscale check (-SkipTailscaleCheck)'
        return
    }

    $vendorReadme = Join-Path $Root 'third_party\tailscale\README.md'
    $fetchScript = Join-Path $Root 'scripts\fetch-tailscale.ps1'
    $downloadPage = 'https://tailscale.com/download/windows'

    if (-not $Info.Installed) {
        Write-Host ''
        Write-Host '[mesh-node] Tailscale 未安装。本服务远程地址依赖 Tailscale overlay。' -ForegroundColor Yellow
        Write-Host "  说明: $vendorReadme"
        Write-Host "  拉取安装包: powershell -File `"$fetchScript`""
        Write-Host "  官网: $downloadPage"
        $installer = Get-LocalTailscaleInstaller
        if ($installer) {
            Write-Host "  本地安装包: $installer" -ForegroundColor Cyan
        } else {
            Write-Host '  本地 packages/ 为空，请先 fetch-tailscale.ps1' -ForegroundColor DarkYellow
        }

        if (Test-CanPrompt) {
            if ($installer) {
                $ans = Read-Host '是否现在打开本地安装程序？ [Y/n]'
                if ([string]::IsNullOrWhiteSpace($ans) -or $ans -match '^(y|yes)$') {
                    Start-Process -FilePath $installer
                    Write-Host '已打开安装程序。装完并登录 Tailscale 后请重新运行 start。' -ForegroundColor Cyan
                    exit 2
                }
            } else {
                $ans = Read-Host '是否打开官网下载页？ [Y/n]'
                if ([string]::IsNullOrWhiteSpace($ans) -or $ans -match '^(y|yes)$') {
                    Start-Process $downloadPage
                }
            }
            $cont = Read-Host '未装 Tailscale 仍继续启动（仅本机/局域网）？ [y/N]'
            if ($cont -notmatch '^(y|yes)$') {
                Write-Host '已取消启动。' -ForegroundColor Yellow
                exit 2
            }
        } else {
            Write-Warning '非交互环境：未安装 Tailscale，继续启动（地址可能只有局域网/本机）'
        }
        return
    }

    if (-not $Info.LoggedIn -or -not $Info.TailscaleIp) {
        Write-Host ''
        Write-Host '[mesh-node] Tailscale 已安装，但未拿到 overlay IP（可能未登录或未连接）。' -ForegroundColor Yellow
        Write-Host '  请打开 Tailscale 客户端登录同一 tailnet，再启动以便 Gist 写入正确地址。'
        if ($Info.CliPath) { Write-Host "  CLI: $($Info.CliPath)" }
        if (Test-CanPrompt) {
            $cont = Read-Host '仍继续启动？ [Y/n]'
            if ($cont -match '^(n|no)$') {
                Write-Host '已取消启动。' -ForegroundColor Yellow
                exit 2
            }
        } else {
            Write-Warning '非交互环境：Tailscale 未就绪，继续启动'
        }
    }
}

$hostInfo = Get-HostIdentity
Assert-TailscaleReady -Info $hostInfo

$HostName = $hostInfo.HostName
if (-not $AdvertiseHost) {
    if ($env:MESH_NODE_ADVERTISE_HOST) {
        $AdvertiseHost = $env:MESH_NODE_ADVERTISE_HOST
    } else {
        $AdvertiseHost = $hostInfo.AdvertiseHost
    }
}
$env:MESH_NODE_ADVERTISE_HOST = $AdvertiseHost
$env:MESH_NODE_HOST_NAME = $HostName

# Supplement display name with host name
if ($Name -eq 'home-server' -or [string]::IsNullOrWhiteSpace($Name)) {
    $Name = "home-server@$HostName"
}
Write-Step "HostName = $HostName"
Write-Step "AdvertiseHost = $AdvertiseHost"
Write-Step ("Tailscale = installed={0} loggedIn={1}" -f $hostInfo.Installed, $hostInfo.LoggedIn)
if ($hostInfo.TailscaleDns) { Write-Step "TailscaleDns = $($hostInfo.TailscaleDns)" }
if ($hostInfo.TailscaleIp) { Write-Step "TailscaleIp = $($hostInfo.TailscaleIp)" }
Write-Step "DisplayName = $Name"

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
Write-Host "  host:   $HostName"

function Sync-HostGistSafe {
    if ($SkipGist) {
        Write-Step "Skip gist sync (-SkipGist)"
        return
    }
    try {
        & (Join-Path $Root 'scripts\sync-host-gist.ps1') `
            -Port $chosenPort `
            -AdvertiseHost $AdvertiseHost `
            -DisplayName $Name `
            -HostName $HostName `
            -TailscaleDns $hostInfo.TailscaleDns `
            -TailscaleIp $hostInfo.TailscaleIp `
            -DataDir (Join-Path $Root 'data')
    } catch {
        Write-Warning "gist sync failed: $_"
    }
}

if ($Background) {
    Start-Process -FilePath $exe -ArgumentList $argList -WorkingDirectory $Root -WindowStyle Hidden
    Start-Sleep -Seconds 1
    try {
        $h = Invoke-RestMethod -Uri "http://127.0.0.1:$chosenPort/health" -TimeoutSec 3
        Write-Step "Ready ok=$($h.ok) nodeId=$($h.nodeId) hostName=$($h.hostName) port=$($h.port)"
    } catch {
        Write-Warning "Process started but health check failed: $_"
    }
    Sync-HostGistSafe
} else {
    # sync first snapshot then run foreground
    Sync-HostGistSafe
    & $exe @argList
}