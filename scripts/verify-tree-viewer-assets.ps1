# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param()

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$viewerRoot = Join-Path $repoRoot "internal\phylo\viewer_assets"

foreach ($required in @(
    "index.html",
    "phgo-icon.png",
    "assets\index.css",
    "assets\index.js",
    "assets\msaexpor\pdf.js"
)) {
    $path = Join-Path $viewerRoot $required
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Local tree viewer assets are missing required file: $required"
    }
}

$viewerScript = Get-Content -LiteralPath (Join-Path $viewerRoot "assets\index.js") -Raw
foreach ($marker in @("phgo-toggle-analysis-details", "Analysis details", "Copy all")) {
    if (-not $viewerScript.Contains($marker)) {
        throw "Local tree viewer bundle is missing the analysis-details marker: $marker"
    }
}

Write-Host "Verified local tree viewer assets."
