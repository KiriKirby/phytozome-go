# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
$ErrorActionPreference = "Stop"

function Get-PhytozomeRepoRoot {
    return (Split-Path -Parent $PSScriptRoot)
}

function Get-WindowsWezTermCacheRoot {
    param([string]$RepoRoot)
    return (Join-Path $RepoRoot "bin\tooling\windows-wezterm")
}

function Get-LinuxWezTermCacheRoot {
    param([string]$RepoRoot)
    return (Join-Path $RepoRoot "bin\tooling\linux-wezterm")
}

function Get-MacOSWezTermCacheRoot {
    param([string]$RepoRoot)
    return (Join-Path $RepoRoot "bin\tooling\macos-wezterm")
}

function Get-PreparedWindowsWezTermDir {
    param([string]$RepoRoot, [string]$Tag)
    return (Join-Path (Get-WindowsWezTermCacheRoot $RepoRoot) "prepared-$Tag")
}

function Get-LatestWezTermRelease {
    $gh = Get-Command gh -ErrorAction SilentlyContinue
    if ($gh) {
        $json = (& $gh.Source api repos/wezterm/wezterm/releases/latest | Out-String)
        if ($LASTEXITCODE -eq 0 -and -not [string]::IsNullOrWhiteSpace($json)) {
            return ($json | ConvertFrom-Json)
        }
    }
    return Invoke-RestMethod -Uri "https://api.github.com/repos/wezterm/wezterm/releases/latest"
}

function Resolve-WezTermWindowsRelease {
    param([string]$Version = "latest")
    if ($Version -eq "latest") {
        $latest = Get-LatestWezTermRelease
        $tag = [string]$latest.tag_name
        $asset = $latest.assets | Where-Object { $_.name -eq "WezTerm-windows-$tag.zip" } | Select-Object -First 1
        if (-not $asset) { throw "Could not find WezTerm Windows zip asset for release $tag" }
        return [pscustomobject]@{ Tag = $tag; ZipName = [string]$asset.name; URL = [string]$asset.browser_download_url }
    }
    $tag = $Version
    return [pscustomobject]@{ Tag = $tag; ZipName = "WezTerm-windows-$tag.zip"; URL = "https://github.com/wezterm/wezterm/releases/download/$tag/WezTerm-windows-$tag.zip" }
}

function Resolve-WezTermLinuxRelease {
    param([string]$Version = "latest")
    if ($Version -eq "latest") {
        $latest = Get-LatestWezTermRelease
        $tag = [string]$latest.tag_name
        $asset = $latest.assets | Where-Object { $_.name -eq "WezTerm-$tag-Ubuntu20.04.AppImage" } | Select-Object -First 1
        if (-not $asset) { throw "Could not find WezTerm Linux AppImage asset for release $tag" }
        return [pscustomobject]@{ Tag = $tag; Name = [string]$asset.name; URL = [string]$asset.browser_download_url }
    }
    $tag = $Version
    return [pscustomobject]@{ Tag = $tag; Name = "WezTerm-$tag-Ubuntu20.04.AppImage"; URL = "https://github.com/wezterm/wezterm/releases/download/$tag/WezTerm-$tag-Ubuntu20.04.AppImage" }
}

function Resolve-WezTermMacOSRelease {
    param([string]$Version = "latest")
    if ($Version -eq "latest") {
        $latest = Get-LatestWezTermRelease
        $tag = [string]$latest.tag_name
        $asset = $latest.assets | Where-Object { $_.name -eq "WezTerm-macos-$tag.zip" } | Select-Object -First 1
        if (-not $asset) { throw "Could not find WezTerm macOS zip asset for release $tag" }
        return [pscustomobject]@{ Tag = $tag; Name = [string]$asset.name; URL = [string]$asset.browser_download_url }
    }
    $tag = $Version
    return [pscustomobject]@{ Tag = $tag; Name = "WezTerm-macos-$tag.zip"; URL = "https://github.com/wezterm/wezterm/releases/download/$tag/WezTerm-macos-$tag.zip" }
}

function Write-PhytozomeWezTermConfig {
    param([string]$Path, [string]$Version = "dev")
    $repoRoot = Get-PhytozomeRepoRoot
    $templatePath = Join-Path $repoRoot "assets\wezterm-config\wezterm.lua.template"
    if (-not (Test-Path -LiteralPath $templatePath -PathType Leaf)) {
        throw "Missing pinned PHgo WezTerm config. Run scripts\prepare-wezterm-config-release.ps1 first."
    }
    $template = [System.IO.File]::ReadAllText($templatePath)
    $placeholder = "__PHGO_BUILD_VERSION__"
    if (-not $template.Contains($placeholder)) {
        throw "PHgo WezTerm config template is missing $placeholder"
    }
    $safeVersion = ($Version -replace "'", "''")
    $config = $template.Replace($placeholder, $safeVersion)
    [System.IO.File]::WriteAllText($Path, $config, [System.Text.UTF8Encoding]::new($false))
}
