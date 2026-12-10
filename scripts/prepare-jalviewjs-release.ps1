# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param([switch]$Force)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$manifest = Get-Content -LiteralPath (Join-Path $repoRoot "internal\phylo\jalviewjs-release.json") -Raw | ConvertFrom-Json
$releaseUrl = "https://github.com/$($manifest.release_repository)/releases/download/$($manifest.release_tag)/$($manifest.asset)"
$cacheDir = Join-Path $repoRoot "bin\jalviewjs-release-cache\$($manifest.release_tag)"
$archivePath = Join-Path $cacheDir $manifest.asset
$targetDir = Join-Path $repoRoot "internal\phylo\viewer_assets\assets\jalviewjs"
. (Join-Path $PSScriptRoot "network-retry.ps1")

New-Item -ItemType Directory -Force -Path $cacheDir | Out-Null
if ($Force -or -not (Test-Path -LiteralPath $archivePath -PathType Leaf)) {
    Invoke-WebRequestWithRetry -Uri $releaseUrl -OutFile $archivePath
}
$actualHash = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actualHash -ne ([string]$manifest.sha256).ToLowerInvariant()) {
    throw "JalviewJS release SHA-256 mismatch: expected $($manifest.sha256), got $actualHash"
}

$extractDir = Join-Path $cacheDir ("extract-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $extractDir | Out-Null
try {
    tar -xzf $archivePath -C $extractDir
    if ($LASTEXITCODE -ne 0) { throw "Could not extract JalviewJS release archive." }
    $sourceDir = Join-Path $extractDir "jalviewjs"
    foreach ($required in @("phgo-bridge.js", "swingjs\swingjs2.js", "LICENSE")) {
        if (-not (Test-Path -LiteralPath (Join-Path $sourceDir $required) -PathType Leaf)) {
            throw "JalviewJS release is missing required file: $required"
        }
    }
    Remove-Item -LiteralPath $targetDir -Recurse -Force -ErrorAction SilentlyContinue
    Copy-Item -LiteralPath $sourceDir -Destination $targetDir -Recurse -Force
} finally {
    Remove-Item -LiteralPath $extractDir -Recurse -Force -ErrorAction SilentlyContinue
}
Write-Host "Prepared JalviewJS runtime from $($manifest.release_repository)@$($manifest.release_tag)."
