# The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0).
param(
    [Parameter(Mandatory = $true)][string]$SourceRoot,
    [Parameter(Mandatory = $true)][string]$IQTreeExecutable
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$catalogPath = Join-Path $repoRoot "internal\phylo\iqtree_options.go"
$parseArgPath = Join-Path $SourceRoot "utils\tools.cpp"
foreach ($required in @($catalogPath, $parseArgPath, $IQTreeExecutable)) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "IQ-TREE option audit input is missing: $required"
    }
}

$catalogText = Get-Content -LiteralPath $catalogPath -Raw
$catalogFlags = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::Ordinal)
foreach ($match in [regex]::Matches($catalogText, 'iq(?:RequiredValue|Value|Bool)\([^\r\n]*?"(-{1,2}[^" ]+)"')) {
    [void]$catalogFlags.Add($match.Groups[1].Value)
}

$managedFlags = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::Ordinal)
foreach ($flag in @("-s", "--prefix", "-pre", "--redo", "-redo", "-h", "--help", "-V", "--version")) {
    [void]$managedFlags.Add($flag)
}

$sourceText = Get-Content -LiteralPath $parseArgPath -Raw
$sourceFlags = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::Ordinal)
foreach ($match in [regex]::Matches($sourceText, 'strcmp\(argv\[cnt\],\s*"([^"]+)"\)')) {
    [void]$sourceFlags.Add($match.Groups[1].Value)
}
$helpText = (& $IQTreeExecutable -hh 2>&1 | Out-String)
if ($LASTEXITCODE -ne 0 -or -not $helpText.Contains("IQ-TREE version")) {
    throw "Could not read IQ-TREE extended help from $IQTreeExecutable"
}
$notInSourceOrHelp = @($catalogFlags | Where-Object {
    -not $sourceFlags.Contains($_) -and $helpText -notmatch ("(?m)(?<![A-Za-z0-9_])" + [regex]::Escape($_) + "(?![A-Za-z0-9_-])")
} | Sort-Object -CaseSensitive)
if ($notInSourceOrHelp.Count -gt 0) {
    throw "Catalog flags absent from parseArg and extended help: $($notInSourceOrHelp -join ', ')"
}

# AliSim, Gentrius, consensus-only, RF-distance-only, and random-tree modes are
# separate programs/workflows, not alignment-to-tree inference. All ordinary
# inference sections plus pathogen, dating, and miscellaneous expert controls
# remain in scope.
$inTreeInferenceSection = $true
$missingHelpRows = [System.Collections.Generic.List[string]]::new()
foreach ($line in ($helpText -split "`r?`n")) {
    $trimmed = $line.Trim()
    if ($trimmed.StartsWith("ALISIM:") -or
        $trimmed.StartsWith("ANALYSIS WITH GENTRIUS") -or
        $trimmed.StartsWith("CONSENSUS RECONSTRUCTION:") -or
        $trimmed.StartsWith("TREE DISTANCE BY") -or
        $trimmed.StartsWith("GENERATING RANDOM TREES:")) {
        $inTreeInferenceSection = $false
        continue
    }
    if ($trimmed.StartsWith("GENOMIC EPIDEMIOLOGICAL ANALYSIS:") -or
        $trimmed.StartsWith("TIME TREE RECONSTRUCTION:") -or
        $trimmed.StartsWith("MISCELLANEOUS:")) {
        $inTreeInferenceSection = $true
        continue
    }
    if (-not $inTreeInferenceSection -or -not $trimmed.StartsWith("-")) {
        continue
    }
    $rowFlags = @([regex]::Matches($trimmed, '(?<![A-Za-z0-9_])(-{1,2}[A-Za-z][A-Za-z0-9_-]*)') | ForEach-Object { $_.Groups[1].Value })
    if ($rowFlags.Count -eq 0) {
        continue
    }
    $covered = $false
    foreach ($flag in $rowFlags) {
        if ($catalogFlags.Contains($flag) -or $managedFlags.Contains($flag)) {
            $covered = $true
            break
        }
    }
    if (-not $covered) {
        $missingHelpRows.Add($trimmed)
    }
}
if ($missingHelpRows.Count -gt 0) {
    throw "Unmapped tree-inference help rows:`n$($missingHelpRows -join "`n")"
}

Write-Host "IQ-TREE option audit passed."
Write-Host "  parseArg tokens: $($sourceFlags.Count)"
Write-Host "  PHgo canonical tree-inference options: $($catalogFlags.Count)"
Write-Host "  Separate modes deliberately excluded: AliSim, Gentrius, consensus/RF utilities, random-tree generation"
