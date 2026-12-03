#Requires -Version 5.1
<#
.SYNOPSIS
  Sync unified host endpoint gist (hub + mesh-node) when content differs.
#>
param(
    [Parameter(Mandatory = $true)][int]$Port,
    [string]$AdvertiseHost = '',
    [string]$DisplayName = 'home-server',
    [string]$HostName = $env:COMPUTERNAME,
    [string]$TailscaleDns = '',
    [string]$TailscaleIp = '',
    [string]$LanIp = '',
    [int]$HubPort = 8765,
    [string]$HubToken = 'lhub',
    [string]$GistId = '',
    [string]$DataDir = ''
)

$ErrorActionPreference = 'Continue'
function Write-Step([string]$msg) { Write-Host "[gist] $msg" -ForegroundColor DarkYellow }

if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
    Write-Warning 'gh not found; skip gist sync'
    return
}

$ProjectRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not $DataDir) { $DataDir = Join-Path $ProjectRoot 'data' }
New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
$idFile = Join-Path $DataDir 'host-gist.id'
$fileName = 'mesh-node-host.json'

if (-not $GistId) {
    if ($env:MESH_NODE_HOST_GIST_ID) { $GistId = $env:MESH_NODE_HOST_GIST_ID.Trim() }
    elseif (Test-Path $idFile) { $GistId = (Get-Content $idFile -Raw).Trim() }
}
if ($env:LHUB_PORT) { $HubPort = [int]$env:LHUB_PORT }
if ($env:LHUB_TOKEN) { $HubToken = "$env:LHUB_TOKEN".Trim() }

function Get-LanIp {
    try {
        $cand = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
            Where-Object {
                $_.IPAddress -notlike '127.*' -and
                $_.IPAddress -notlike '100.*' -and
                $_.IPAddress -notlike '172.3*' -and
                $_.PrefixOrigin -ne 'WellKnown'
            } |
            Sort-Object { if ($_.IPAddress -like '192.168.*') { 0 } else { 1 } } |
            Select-Object -First 1
        if ($cand) { return "$($cand.IPAddress)" }
    } catch {}
    return ''
}

if (-not $TailscaleIp) {
    $ts = Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe'
    if (Test-Path $ts) {
        $TailscaleIp = ((& $ts ip -4 2>$null | Select-Object -First 1) + '').Trim()
    }
}
if (-not $LanIp) { $LanIp = Get-LanIp }
if (-not $AdvertiseHost) {
    if ($TailscaleDns) { $AdvertiseHost = $TailscaleDns }
    elseif ($TailscaleIp) { $AdvertiseHost = $TailscaleIp }
    else { $AdvertiseHost = $HostName }
}

$overlay = if ($TailscaleIp) { $TailscaleIp } else { $AdvertiseHost }
$endpoints = @()
if ($overlay) {
    $endpoints += [ordered]@{ address = "$overlay"; network = 'overlay'; priority = 1 }
}
if ($LanIp) {
    $endpoints += [ordered]@{ address = "$LanIp"; network = 'lan'; priority = 2 }
}

$hubPrimary = [ordered]@{
    address     = "$overlay"
    port        = $HubPort
    url         = "ws://${overlay}:$HubPort"
    connect_uri = "lhub://connect?host=${overlay}&port=$HubPort&token=$HubToken"
}

$hubService = [ordered]@{
    id        = 'hub'
    host_name = "$HostName"
    port      = $HubPort
    token     = "$HubToken"
    protocol  = 'ws'
}

$meshPrimary = [ordered]@{
    address = "$overlay"
    port    = $Port
    url     = "http://${overlay}:$Port/"
}

$meshService = [ordered]@{
    id             = 'mesh-node'
    host_name      = "$HostName"
    display_name   = "$DisplayName"
    advertise_host = "$AdvertiseHost"
    tailscale_dns  = "$TailscaleDns"
    port           = $Port
    protocol       = 'http'
    urls           = [ordered]@{
        health = "http://${AdvertiseHost}:$Port/health"
        home   = "http://${AdvertiseHost}:$Port/"
        music  = "http://${AdvertiseHost}:$Port/"
        tracks = "http://${AdvertiseHost}:$Port/api/tracks"
        local  = "http://127.0.0.1:$Port/"
    }
    primary        = $meshPrimary
}

# Unified doc:
# - top-level service/primary/endpoints keep LHub-compatible shape
# - services.hub / services.mesh_node hold both runtimes
$stable = [ordered]@{
    schema_version = 1
    host_name      = "$HostName"
    display_name   = "$DisplayName"
    tailscale_dns  = "$TailscaleDns"
    endpoints      = $endpoints
    service        = $hubService
    primary        = $hubPrimary
    services       = [ordered]@{
        hub       = ([ordered]@{
            id        = $hubService.id
            host_name = $hubService.host_name
            port      = $hubService.port
            token     = $hubService.token
            protocol  = $hubService.protocol
            primary   = $hubPrimary
        })
        mesh_node = $meshService
    }
}

function Get-StableJson($obj) { ($obj | ConvertTo-Json -Depth 10 -Compress) }
$stableJson = Get-StableJson $stable
$doc = [ordered]@{}
foreach ($k in $stable.Keys) { $doc[$k] = $stable[$k] }
$doc['updated_at'] = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$fullJson = ($doc | ConvertTo-Json -Depth 10)

function Get-RemoteStable([string]$id) {
    $raw = & gh gist view $id -f $fileName 2>$null
    if (-not $raw) { return $null }
    try {
        $o = $raw | ConvertFrom-Json
        # Drop updated_at for compare by re-serializing known stable shape via local rebuild is hard;
        # compare after removing updated_at property.
        $o.PSObject.Properties.Remove('updated_at') | Out-Null
        $o.PSObject.Properties.Remove('updatedAt') | Out-Null
        return (($o | ConvertTo-Json -Depth 10 -Compress))
    } catch { return $null }
}

function Normalize-Json([string]$json) {
    try {
        $o = $json | ConvertFrom-Json
        return (($o | ConvertTo-Json -Depth 10 -Compress))
    } catch { return $json }
}

function Set-GistContent([string]$id, [string]$json) {
    # ConvertTo-Json on a hashtable nests poorly for large string content;
    # encode content as a JSON string literal, then wrap the gist files payload.
    $contentLiteral = $json | ConvertTo-Json
    $payload = "{`"files`":{`"$fileName`":{`"content`":$contentLiteral}}}"
    $payloadPath = Join-Path $env:TEMP ("gist-patch-" + $id + ".json")
    [System.IO.File]::WriteAllText($payloadPath, $payload, [Text.UTF8Encoding]::new($false))
    & gh api -X PATCH ("gists/" + $id) --input $payloadPath 1>$null 2>$null
    $code = $LASTEXITCODE
    Remove-Item $payloadPath -Force -ErrorAction SilentlyContinue
    if ($code -ne 0) { throw "gist patch failed for $id" }
}

$localNorm = Normalize-Json $stableJson

if ($GistId) {
    $remoteRaw = & gh gist view $GistId -f $fileName 2>$null
    $remoteNorm = $null
    if ($remoteRaw) {
        try {
            $ro = $remoteRaw | ConvertFrom-Json
            if ($ro.PSObject.Properties.Name -contains 'updated_at') {
                $ro.PSObject.Properties.Remove('updated_at')
            }
            if ($ro.PSObject.Properties.Name -contains 'updatedAt') {
                $ro.PSObject.Properties.Remove('updatedAt')
            }
            $remoteNorm = Normalize-Json (($ro | ConvertTo-Json -Depth 10 -Compress))
        } catch {}
    }
    if ($remoteNorm -and ($remoteNorm -eq $localNorm)) {
        Write-Step ("unchanged (" + $GistId + ")")
        Write-Host ("  https://gist.github.com/liangweihao/" + $GistId)
        return
    }
    Write-Step ("diff detected -> updating " + $GistId)
    Set-GistContent -id $GistId -json $fullJson
    Write-Step 'updated'
    Write-Host ("  https://gist.github.com/liangweihao/" + $GistId)
    return
}

Write-Step 'creating public host gist...'
$tmpNamed = Join-Path $env:TEMP $fileName
Set-Content -Path $tmpNamed -Value $fullJson -Encoding UTF8
$out = & gh gist create $tmpNamed --public -d ("mesh-node-runtime host endpoint (" + $HostName + ")") 2>&1 | Out-String
Remove-Item $tmpNamed -Force -ErrorAction SilentlyContinue
Write-Host $out.Trim()
$GistId = $null
if ($out -match 'gist\.github\.com/(?:[^/\s]+/)?([a-f0-9]+)') {
    $GistId = $Matches[1]
}
if (-not $GistId) { throw ('failed to parse gist id from: ' + $out) }
Set-Content -Path $idFile -Value $GistId -Encoding ASCII
Write-Step ('created ' + $GistId + ' (saved data/host-gist.id)')
Write-Host ("  https://gist.github.com/liangweihao/" + $GistId)