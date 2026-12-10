# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
# you may not use this file except in compliance with the License. You may obtain a copy of the License at
# https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
# basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
# Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
# wangsychn. All Rights Reserved. Contributor(s): .

param(
    [string]$Version = "latest",
    [switch]$Force
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "windows-wezterm-common.ps1")
. (Join-Path $PSScriptRoot "network-retry.ps1")

$repoRoot = Get-PhytozomeRepoRoot
$cacheRoot = Get-WindowsWezTermCacheRoot $repoRoot
$release = Resolve-WezTermWindowsRelease $Version
$preparedDir = Get-PreparedWindowsWezTermDir $repoRoot $release.Tag
$downloadZip = Join-Path $cacheRoot $release.ZipName
$extractDir = Join-Path $cacheRoot ("extract-" + [IO.Path]::GetFileNameWithoutExtension($release.ZipName))
$lockPath = Join-Path $cacheRoot "prepare.lock"

New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null

$lockStream = $null
try {
    $deadline = (Get-Date).AddMinutes(3)
    while ($true) {
        try {
            $lockStream = [System.IO.File]::Open($lockPath, [System.IO.FileMode]::OpenOrCreate, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None)
            break
        } catch {
            if ((Get-Date) -ge $deadline) {
                throw "Timed out waiting for the Windows WezTerm preparation lock: $lockPath"
            }
            Start-Sleep -Milliseconds 500
        }
    }

    if ($Force) {
        Remove-Item -LiteralPath $preparedDir -Recurse -Force -ErrorAction SilentlyContinue
    }

    if (-not (Test-Path -LiteralPath $downloadZip -PathType Leaf)) {
        Invoke-WebRequestWithRetry -Uri $release.URL -OutFile $downloadZip
    }

    $needsExtract = $Force -or -not (Test-Path -LiteralPath $extractDir -PathType Container)
    if (-not $needsExtract) {
        $existingRoot = Get-ChildItem -LiteralPath $extractDir -Directory | Select-Object -First 1
        if (-not $existingRoot) {
            $needsExtract = $true
        }
    }

    if ($needsExtract) {
        Remove-Item -LiteralPath $extractDir -Recurse -Force -ErrorAction SilentlyContinue
        Expand-Archive -LiteralPath $downloadZip -DestinationPath $extractDir -Force
    }

    $wezRoot = Get-ChildItem -LiteralPath $extractDir -Directory | Select-Object -First 1
    if (-not $wezRoot) {
        throw "Could not find extracted WezTerm directory in: $extractDir"
    }

    Remove-Item -LiteralPath $preparedDir -Recurse -Force -ErrorAction SilentlyContinue
    New-Item -ItemType Directory -Force -Path $preparedDir | Out-Null
    Copy-WezTermRuntimeFiles -WezRoot $wezRoot.FullName -Destination $preparedDir
    & (Join-Path $PSScriptRoot "prepare-wezterm-config-release.ps1")
    Write-PhytozomeWezTermConfig -Path (Join-Path $preparedDir "wezterm.lua") -Version "dev"

    & (Join-Path $PSScriptRoot "update-windows-icon.ps1") -SmallSource "docs\logo3small.png" -LargeSource "docs\logo3large.png"
    & (Join-Path $PSScriptRoot "set-exe-icon.ps1") -ExePath (Join-Path $preparedDir "wezterm.bin") -IconPath (Join-Path $repoRoot "cmd\phytozome-go-winlauncher\phytozome-go.ico")

    Push-Location $repoRoot
    try {
        go build -trimpath -ldflags="-H=windowsgui -X main.version=dev" -o (Join-Path $preparedDir "phytozome-go.exe") .\cmd\phytozome-go-winlauncher
    } finally {
        Pop-Location
    }

    Write-Host "Prepared Windows WezTerm runtime:"
    Write-Host "  $preparedDir"
    Write-Host "Release:"
    Write-Host "  $($release.Tag)"
} finally {
    if ($lockStream -ne $null) {
        $lockStream.Dispose()
    }
}
