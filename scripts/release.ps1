# Create and push the next release tag (vX.Y.Z.W). GitHub Actions (.github/workflows/release.yml)
# builds the binaries and publishes the GitHub release on tag push.
# Usage: scripts\release.ps1 [-Version 0.0.0.3] [-Remote origin] [-DryRun]
param(
    [string]$Version = "",
    [string]$Remote = "origin",
    [switch]$DryRun
)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

function Fail([string]$msg) {
    Write-Host "release: $msg" -ForegroundColor Red
    exit 1
}

$branch = ((git rev-parse --abbrev-ref HEAD 2>$null) | Select-Object -First 1)
if ($branch -ne 'main') { Fail "need a clean 'main' branch (current: $branch)" }
if (((git status --porcelain 2>$null) | Out-String).Trim()) { Fail 'working tree is dirty' }

$latest = ((git tag --list 'v*' --sort=-v:refname 2>$null) | Select-Object -First 1)
if ($Version) {
    $ver = $Version.Trim()
    if ($ver -match '^[vV]') { $ver = $ver.Substring(1) }
} elseif (-not $latest) {
    $ver = '0.0.0.1'
} else {
    if ($latest -notmatch '^v(\d+)\.(\d+)\.(\d+)\.(\d+)$') { Fail "latest tag '$latest' is not vX.Y.Z.W" }
    $ver = "$($Matches[1]).$($Matches[2]).$($Matches[3]).$([int]$Matches[4] + 1)"
}
if ($ver -notmatch '^\d+\.\d+\.\d+\.\d+$') { Fail "version '$ver' must match X.Y.Z.W" }
$tag = "v$ver"

if ((git tag --list $tag 2>$null)) { Fail "tag $tag already exists" }

if ($DryRun) {
    Write-Host "Would tag $tag and push to $Remote"
    exit 0
}

git tag -a $tag -m "ARES $tag"
if ($LASTEXITCODE -ne 0) { Fail "failed to create tag $tag" }
git push $Remote $tag
if ($LASTEXITCODE -ne 0) {
    # Remove the local tag so the next run computes the same version.
    git tag -d $tag | Out-Null
    Fail "failed to push $tag to $Remote (local tag removed)"
}
Write-Host "Pushed $tag to $Remote. GitHub Actions will build and publish the release."
