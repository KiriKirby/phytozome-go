# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
# you may not use this file except in compliance with the License. You may obtain a copy of the License at
# https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
# basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
# Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
# wangsychn. All Rights Reserved. Contributor(s): .

param(
    [string]$Version = "main",
    [string]$BuildVersion = "dev",
    [switch]$Prepare,
    [switch]$SkipZip,
    [switch]$UseLocalTreeViewerAssets
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "windows-wezterm-common.ps1")

function Invoke-GoBuild {
	param(
		[string]$Label,
		[string[]]$Arguments
	)
	go @Arguments
	if ($LASTEXITCODE -ne 0) {
		throw "$Label failed with exit code $LASTEXITCODE"
	}
}

$repoRoot = Get-PhytozomeRepoRoot
$sourceBuild = $Version -eq "main" -or $Version.StartsWith("source:", [System.StringComparison]::OrdinalIgnoreCase)
$phgoReleaseBuild = $Version.StartsWith("phgo-release:", [System.StringComparison]::OrdinalIgnoreCase)
if ($phgoReleaseBuild) {
    $releaseTag = $Version.Substring("phgo-release:".Length)
    if ([string]::IsNullOrWhiteSpace($releaseTag)) {
        $releaseTag = "latest"
    }
    $preparedDir = (& (Join-Path $PSScriptRoot "prepare-windows-wezterm-phgo-release.ps1") -Tag $releaseTag | Select-Object -Last 1)
    if ([string]::IsNullOrWhiteSpace($preparedDir)) {
        throw "PHgo release did not return a prepared WezTerm runtime directory."
    }
} elseif ($sourceBuild) {
    $revision = if ($Version -eq "main") { "main" } else { $Version.Substring("source:".Length) }
    $preparedDir = (& (Join-Path $PSScriptRoot "prepare-windows-wezterm-source.ps1") -Revision $revision | Select-Object -Last 1)
    if ([string]::IsNullOrWhiteSpace($preparedDir)) {
        throw "WezTerm source build did not return a prepared runtime directory."
    }
} else {
    $release = Resolve-WezTermWindowsRelease $Version
    $preparedDir = Get-PreparedWindowsWezTermDir $repoRoot $release.Tag
}
$bundleDir = Join-Path $repoRoot "bin\phytozome-go_windows_amd64_wezterm"
$appPath = Join-Path $bundleDir "core.bin"
$zipPath = Join-Path $repoRoot "bin\phytozome-go_windows_amd64_wezterm.zip"
$runtimeSourceDir = Join-Path $repoRoot "assets\mega-phgo-runtime\windows-amd64\runtime"
& (Join-Path $PSScriptRoot "prepare-wezterm-config-release.ps1")

if (-not $sourceBuild -and -not $phgoReleaseBuild -and (
    $Prepare -or
    -not (Test-Path -LiteralPath (Join-Path $preparedDir "wezterm.bin") -PathType Leaf) -or
    -not (Test-Path -LiteralPath (Join-Path $preparedDir "phytozome-go.exe") -PathType Leaf) -or
    (Test-Path -LiteralPath (Join-Path $preparedDir "mesa") -PathType Container)
)) {
    & (Join-Path $PSScriptRoot "prepare-windows-wezterm.ps1") -Version $release.Tag
}
& (Join-Path $PSScriptRoot "prepare-mega-phgo-runtime-release.ps1")
if ($UseLocalTreeViewerAssets) {
    & (Join-Path $PSScriptRoot "verify-tree-viewer-assets.ps1")
    & (Join-Path $PSScriptRoot "verify-jalviewjs-assets.ps1")
} else {
    & (Join-Path $PSScriptRoot "prepare-tree-viewer-release.ps1")
    & (Join-Path $PSScriptRoot "prepare-jalviewjs-release.ps1")
}
& (Join-Path $PSScriptRoot "prepare-mega-phgo-runtime.ps1")

Remove-Item -LiteralPath $bundleDir -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $bundleDir | Out-Null

Copy-Item -Path (Join-Path $preparedDir "*") -Destination $bundleDir -Recurse -Force
Copy-Item -Path (Join-Path $runtimeSourceDir "*") -Destination $bundleDir -Force
Remove-Item -LiteralPath (Join-Path $bundleDir "mesa") -Recurse -Force -ErrorAction SilentlyContinue
Remove-Item -LiteralPath (Join-Path $bundleDir "opengl32.dll") -Force -ErrorAction SilentlyContinue
Write-PhytozomeWezTermConfig -Path (Join-Path $bundleDir "wezterm.lua") -Version $BuildVersion
$generatedConfigPath = Join-Path $bundleDir "wezterm.lua"
$generatedConfig = Get-Content -LiteralPath $generatedConfigPath -Raw
if ($generatedConfig -match '(?m)^\s*show_close_tab_button_in_tabs\s*=') {
    throw "Generated WezTerm config contains unsupported field show_close_tab_button_in_tabs."
}
foreach ($requiredConfig in @(
    'use_fancy_tab_bar = true',
    'max_fps = 30',
    'initial_cols = 120',
    'initial_rows = 34',
    'PHGO_WEZTERM_RENDERER = renderer_kind',
    "window_decorations = is_windows and 'INTEGRATED_BUTTONS|RESIZE'",
    "integrated_title_button_style = 'Windows'",
    "integrated_title_buttons = { 'Hide', 'Maximize', 'Close' }"
)) {
    if (-not $generatedConfig.Contains($requiredConfig)) {
        throw "Generated WezTerm config is missing required window/tab setting: $requiredConfig"
    }
}
foreach ($forbiddenConfig in @('max_fps = 120', 'alternate_buffer_wheel_scroll_speed', 'mouse_scroll_alternate_buffer_emulation')) {
    if ($generatedConfig.Contains($forbiddenConfig)) {
        throw "Generated WezTerm config contains fixed/obsolete display setting: $forbiddenConfig"
    }
}
$probeDir = Join-Path ([System.IO.Path]::GetTempPath()) ("phgo-wezterm-config-probe-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $probeDir | Out-Null
try {
    foreach ($runtimeFile in Get-ChildItem -LiteralPath $bundleDir -File) {
        $targetName = $null
        switch ($runtimeFile.Name.ToLowerInvariant()) {
            "wezterm.bin" { $targetName = "wezterm-gui.exe"; break }
            "wezterm-mux-server.bin" { $targetName = "wezterm-mux-server.exe"; break }
            "openconsole.bin" { $targetName = "OpenConsole.exe"; break }
            default { if ($runtimeFile.Extension -ieq ".dll") { $targetName = $runtimeFile.Name } }
        }
        if ($targetName) {
            Copy-Item -LiteralPath $runtimeFile.FullName -Destination (Join-Path $probeDir $targetName)
        }
    }
    $probeStdout = Join-Path $probeDir "stdout.txt"
    $probeStderr = Join-Path $probeDir "stderr.txt"
    $probeExecutable = Join-Path $probeDir "wezterm-gui.exe"
    $probeProcess = Start-Process -FilePath $probeExecutable -ArgumentList @("--config-file", $generatedConfigPath, "show-keys") -WorkingDirectory $bundleDir -RedirectStandardOutput $probeStdout -RedirectStandardError $probeStderr -PassThru -Wait -WindowStyle Hidden
    $probeOutput = @((Get-Content -LiteralPath $probeStdout -Raw -ErrorAction SilentlyContinue), (Get-Content -LiteralPath $probeStderr -Raw -ErrorAction SilentlyContinue)) -join "`n"
    if ($probeProcess.ExitCode -ne 0 -or $probeOutput -match 'Configuration Error|not a valid Config field|deprecated') {
        throw "Bundled WezTerm rejected generated config (exit $($probeProcess.ExitCode)): $probeOutput"
    }
} finally {
    Remove-Item -LiteralPath $probeDir -Recurse -Force -ErrorAction SilentlyContinue
}
Remove-Item -LiteralPath (Join-Path $bundleDir "phytozome-go-window-icon.png") -Force -ErrorAction SilentlyContinue
& (Join-Path $PSScriptRoot "update-windows-icon.ps1") -SmallSource "docs\logo3small.png" -LargeSource "docs\logo3large.png"

Push-Location $repoRoot
try {
	$coreLdflags = "-X main.version=$BuildVersion"
	Invoke-GoBuild "go build core" @("build", "-trimpath", "-ldflags=$coreLdflags", "-o", $appPath, ".\cmd\phytozome-go")
	Invoke-GoBuild "go build launcher" @("build", "-trimpath", "-ldflags=-H=windowsgui -X main.version=$BuildVersion", "-o", (Join-Path $bundleDir "phytozome-go.exe"), ".\cmd\phytozome-go-winlauncher")
	Invoke-GoBuild "go build startup helper" @("build", "-trimpath", "-ldflags=-X main.version=$BuildVersion", "-o", (Join-Path $bundleDir "phgohelper.bin"), ".\cmd\phytozome-go-cleancache")
} finally {
	Pop-Location
}

$apiProbeDir = Join-Path $repoRoot "bin\tooling"
$apiProbePath = Join-Path $apiProbeDir "phytozome-go-api-probe.exe"
New-Item -ItemType Directory -Force -Path $apiProbeDir | Out-Null
Copy-Item -LiteralPath $appPath -Destination $apiProbePath -Force
try {
    $apiDescriptionText = (& $apiProbePath api describe | Out-String)
    if ($LASTEXITCODE -ne 0) {
        throw "Packaged Windows core API probe exited with code $LASTEXITCODE."
    }
    try {
        $apiDescription = $apiDescriptionText | ConvertFrom-Json
    } catch {
        throw "Packaged Windows core API did not emit valid JSON: $($_.Exception.Message)"
    }
    if ($apiDescription.schema_version -ne "phgo.external/v1" -or @($apiDescription.methods).Count -lt 1) {
        throw "Packaged Windows core API discovery response is incomplete."
    }
    foreach ($excludedSurface in @("canvas", "phylogenetic_tree", "multiple_sequence_alignment")) {
        if (@($apiDescription.surface.excluded_surfaces) -notcontains $excludedSurface) {
            throw "Packaged Windows core API discovery response omitted excluded surface '$excludedSurface'."
        }
    }
    Write-Host "Verified packaged Windows external API ($(@($apiDescription.methods).Count) methods)."
} finally {
    Remove-Item -LiteralPath $apiProbePath -Force -ErrorAction SilentlyContinue
}

& (Join-Path $PSScriptRoot "set-exe-icon.ps1") -ExePath (Join-Path $bundleDir "wezterm.bin") -IconPath (Join-Path $repoRoot "cmd\phytozome-go-winlauncher\phytozome-go.ico")

if (-not $SkipZip) {
    Remove-Item -LiteralPath $zipPath -Force -ErrorAction SilentlyContinue
    Compress-Archive -Path (Join-Path $bundleDir "*") -DestinationPath $zipPath -Force
}

Write-Host "Windows WezTerm bundle staged at: $bundleDir"
if (-not $SkipZip) {
    Write-Host "Zip written to: $zipPath"
}
