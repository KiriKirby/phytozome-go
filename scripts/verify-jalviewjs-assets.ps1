# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param()

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$jalviewRoot = Join-Path $repoRoot "internal\phylo\viewer_assets\assets\jalviewjs"

foreach ($required in @("phgo-bridge.js", "swingjs\swingjs2.js", "LICENSE")) {
    $path = Join-Path $jalviewRoot $required
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Local JalviewJS assets are missing required file: $required"
    }
    if ((Get-Item -LiteralPath $path).Length -le 0) {
        throw "Local JalviewJS asset is empty: $required"
    }
}

Write-Host "Verified local JalviewJS assets."
