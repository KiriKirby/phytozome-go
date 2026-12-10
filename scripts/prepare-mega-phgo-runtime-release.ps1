# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param([switch]$Force)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$manifest = Get-Content -LiteralPath (Join-Path $repoRoot "internal\megaphgo\runtime-release.json") -Raw | ConvertFrom-Json
$releaseRoot = "https://github.com/$($manifest.release_repository)/releases/download/$($manifest.release_tag)"
$cacheRoot = Join-Path $repoRoot "bin\mega-phgo-runtime-release-cache\$($manifest.release_tag)"
$runtimeRoot = Join-Path $repoRoot "assets\mega-phgo-runtime"
. (Join-Path $PSScriptRoot "network-retry.ps1")

function Assert-AssetHash([string]$Path, [string]$Expected, [string]$Name) {
    if ([string]::IsNullOrWhiteSpace($Expected)) { throw "Missing SHA-256 in runtime manifest for $Name" }
    $actual = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $Expected.ToLowerInvariant()) { throw "SHA-256 mismatch for ${Name}: expected $Expected, got $actual" }
}

New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null
foreach ($platform in @("windows-amd64", "linux-amd64")) {
    $asset = [string]$manifest.assets.$platform
    $expectedHash = [string]$manifest.sha256.$platform
    if ([string]::IsNullOrWhiteSpace($asset)) { continue }
    $archive = Join-Path $cacheRoot $asset
    if ($Force -or -not (Test-Path -LiteralPath $archive -PathType Leaf)) {
        Invoke-WebRequestWithRetry -Uri "$releaseRoot/$asset" -OutFile $archive
    }
    Assert-AssetHash $archive $expectedHash $asset
    $target = Join-Path $runtimeRoot "$platform\runtime"
    Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction SilentlyContinue
    New-Item -ItemType Directory -Force -Path $target | Out-Null
    if ($asset.EndsWith(".zip", [StringComparison]::OrdinalIgnoreCase)) {
        Expand-Archive -LiteralPath $archive -DestinationPath $target -Force
    } else {
        $staging = Join-Path $cacheRoot ("extract-" + [Guid]::NewGuid().ToString("N"))
        New-Item -ItemType Directory -Force -Path $staging | Out-Null
        try {
            tar -xzf $archive -C $staging
            if ($LASTEXITCODE -ne 0) { throw "Could not extract $asset" }
            $runtimeFiles = @(Get-ChildItem -LiteralPath $staging -File)
            if ($runtimeFiles.Count -lt 2 -or -not ($runtimeFiles.Name -contains "mega-phgo-runtime") -or -not ($runtimeFiles.Name -contains "muscleUnix64.exe")) {
                throw "$asset must contain mega-phgo-runtime and muscleUnix64.exe"
            }
            Copy-Item -LiteralPath $runtimeFiles.FullName -Destination $target -Force
        } finally {
            Remove-Item -LiteralPath $staging -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}
Write-Host "Prepared MEGA PHgo runtime assets from $($manifest.release_repository)@$($manifest.release_tag)."
