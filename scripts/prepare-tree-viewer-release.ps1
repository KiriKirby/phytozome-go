# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param([switch]$Force)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$manifest = Get-Content -LiteralPath (Join-Path $repoRoot "internal\phylo\viewer-release.json") -Raw | ConvertFrom-Json
$releaseUrl = "https://github.com/$($manifest.release_repository)/releases/download/$($manifest.release_tag)/$($manifest.asset)"
$cacheDir = Join-Path $repoRoot "bin\tree-viewer-release-cache\$($manifest.release_tag)"
$archivePath = Join-Path $cacheDir $manifest.asset
$targetRoot = Join-Path $repoRoot "internal\phylo\viewer_assets"
$targetAssets = Join-Path $targetRoot "assets"
. (Join-Path $PSScriptRoot "network-retry.ps1")

New-Item -ItemType Directory -Force -Path $cacheDir | Out-Null
if ($Force -or -not (Test-Path -LiteralPath $archivePath -PathType Leaf)) {
    Invoke-WebRequestWithRetry -Uri $releaseUrl -OutFile $archivePath
}
$actualHash = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actualHash -ne ([string]$manifest.sha256).ToLowerInvariant()) {
    throw "Tree viewer release SHA-256 mismatch: expected $($manifest.sha256), got $actualHash"
}

$extractDir = Join-Path $cacheDir ("extract-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $extractDir | Out-Null
New-Item -ItemType Directory -Force -Path $targetRoot, $targetAssets | Out-Null
try {
    Expand-Archive -LiteralPath $archivePath -DestinationPath $extractDir -Force
    foreach ($required in @("index.html", "phgo-icon.png", "assets\msaexpor\pdf.js")) {
        if (-not (Test-Path -LiteralPath (Join-Path $extractDir $required) -PathType Leaf)) {
            throw "Tree viewer release is missing required asset: $required"
        }
    }
    foreach ($name in @("index.html", "phgo-icon.png")) {
        Remove-Item -LiteralPath (Join-Path $targetRoot $name) -Force -ErrorAction SilentlyContinue
        Copy-Item -LiteralPath (Join-Path $extractDir $name) -Destination (Join-Path $targetRoot $name) -Force
    }
    Get-ChildItem -LiteralPath $targetAssets -Force | Where-Object { $_.Name -ne "jalviewjs" } | Remove-Item -Recurse -Force
    Get-ChildItem -LiteralPath (Join-Path $extractDir "assets") -Force | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination $targetAssets -Recurse -Force
    }
} finally {
    Remove-Item -LiteralPath $extractDir -Recurse -Force -ErrorAction SilentlyContinue
}
Write-Host "Prepared tree viewer assets from $($manifest.release_repository)@$($manifest.release_tag)."
