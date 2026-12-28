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

# Run git with stderr captured: under Windows PowerShell 5.1 with
# $ErrorActionPreference='Stop', native command stderr (warnings, progress, errors)
# becomes a terminating NativeCommandError before $LASTEXITCODE can be checked.
# Sets $script:GitExitCode and returns stdout lines.
function Invoke-Git {
    param([string[]]$GitArgs)
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $lines = & git @GitArgs 2>&1 | ForEach-Object { "$_" }
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prev
    }
    $script:GitExitCode = $code
    return $lines
}

$branch = ((Invoke-Git @('rev-parse', '--abbrev-ref', 'HEAD')) | Select-Object -First 1)
if ($script:GitExitCode -ne 0) { Fail 'git rev-parse failed' }
if ($branch -ne 'main') { Fail "need a clean 'main' branch (current: $branch)" }
if (((Invoke-Git @('status', '--porcelain')) | Out-String).Trim()) { Fail 'working tree is dirty' }

$latest = ((Invoke-Git @('tag', '--list', 'v*', '--sort=-v:refname')) | Select-Object -First 1)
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

if ((Invoke-Git @('tag', '--list', $tag))) { Fail "tag $tag already exists" }

if ($DryRun) {
    Write-Host "Would tag $tag and push to $Remote"
    exit 0
}

Invoke-Git @('tag', '-a', $tag, '-m', "ARES $tag") | Out-Null
if ($script:GitExitCode -ne 0) { Fail "failed to create tag $tag" }
Invoke-Git @('push', $Remote, $tag) | Out-Null
if ($script:GitExitCode -ne 0) {
    # Remove the local tag so the next run computes the same version.
    Invoke-Git @('tag', '-d', $tag) | Out-Null
    Fail "failed to push $tag to $Remote (local tag removed)"
}
Write-Host "Pushed $tag to $Remote. GitHub Actions will build and publish the release."
