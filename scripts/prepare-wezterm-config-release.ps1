# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param([switch]$Force)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$manifest = Get-Content -LiteralPath (Join-Path $repoRoot "internal\wezterm\config-release.json") -Raw | ConvertFrom-Json
$releaseUrl = "https://github.com/$($manifest.release_repository)/releases/download/$($manifest.release_tag)/$($manifest.asset)"
$cacheDir = Join-Path $repoRoot "bin\wezterm-config-release-cache\$($manifest.release_tag)"
$archivePath = Join-Path $cacheDir $manifest.asset
$targetDir = Join-Path $repoRoot "assets\wezterm-config"
. (Join-Path $PSScriptRoot "network-retry.ps1")

New-Item -ItemType Directory -Force -Path $cacheDir | Out-Null
if ($Force -or -not (Test-Path -LiteralPath $archivePath -PathType Leaf)) {
    Invoke-WebRequestWithRetry -Uri $releaseUrl -OutFile $archivePath
}
$actualHash = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actualHash -ne ([string]$manifest.sha256).ToLowerInvariant()) {
    throw "PHgo WezTerm configuration SHA-256 mismatch: expected $($manifest.sha256), got $actualHash"
}
$template = [System.IO.File]::ReadAllText($archivePath)
if (-not $template.Contains("__PHGO_BUILD_VERSION__")) {
    throw "Published PHgo WezTerm template is missing its build-version placeholder."
}
New-Item -ItemType Directory -Force -Path $targetDir | Out-Null
Copy-Item -LiteralPath $archivePath -Destination (Join-Path $targetDir "wezterm.lua.template") -Force
Write-Host "Prepared pinned PHgo WezTerm configuration from $($manifest.release_repository)@$($manifest.release_tag)."
