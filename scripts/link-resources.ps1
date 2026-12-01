#Requires -Version 5.1
<#
.SYNOPSIS
  Link project resource folders to E:\Resource (junction).
#>
param(
    [string]$ResourceRoot = $(if ($env:MESH_NODE_RESOURCE_DIR) { $env:MESH_NODE_RESOURCE_DIR } else { 'E:\Resource' })
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not (Test-Path (Join-Path $Root 'go.mod'))) {
    $Root = Split-Path -Parent $MyInvocation.MyCommand.Path
    if (-not (Test-Path (Join-Path $Root 'go.mod'))) {
        $Root = "d:\code\mesh-node-runtime"
    }
}

function Ensure-Junction([string]$LinkPath, [string]$TargetPath) {
    New-Item -ItemType Directory -Force -Path $TargetPath | Out-Null

    if (Test-Path $LinkPath) {
        $item = Get-Item $LinkPath -Force
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) {
            $current = $null
            try { $current = $item.Target } catch {}
            $joined = if ($current -is [array]) { $current -join ';' } else { "$current" }
            if ($joined -and ($joined -replace '/', '\').TrimEnd('\') -eq ($TargetPath -replace '/', '\').TrimEnd('\')) {
                Write-Host "[link] OK $LinkPath -> $TargetPath"
                return
            }
            Write-Host "[link] recreate $LinkPath"
            cmd /c "rmdir `"$LinkPath`""
        } else {
            # Real directory: move contents then replace with junction
            Write-Host "[link] migrate files from $LinkPath to $TargetPath"
            Get-ChildItem $LinkPath -Force | ForEach-Object {
                $dest = Join-Path $TargetPath $_.Name
                if (-not (Test-Path $dest)) {
                    Move-Item $_.FullName $dest -Force
                } else {
                    Remove-Item $_.FullName -Recurse -Force
                }
            }
            Remove-Item $LinkPath -Recurse -Force
        }
    }

    cmd /c "mklink /J `"$LinkPath`" `"$TargetPath`"" | Out-Host
    Write-Host "[link] created $LinkPath -> $TargetPath"
}

New-Item -ItemType Directory -Force -Path $ResourceRoot | Out-Null
Ensure-Junction -LinkPath (Join-Path $Root 'music') -TargetPath (Join-Path $ResourceRoot 'music')

Write-Host "[link] resource root = $ResourceRoot"
