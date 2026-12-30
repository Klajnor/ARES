# Build ARES (Windows PowerShell): bin\ares.exe with version/provenance in -ldflags.
# Repository comes from ARES_GITHUB_REPO or git remote origin (GitHub owner/repo),
# Upstream from ARES_UPSTREAM_REPO or git remote upstream, Version/Commit from git.
# If the remote is not GitHub, Repository stays empty and the build still succeeds
# (buildinfo.Resolve also falls back to origin/ARES_GITHUB_REPO at runtime).
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$go = $null
$goCmd = Get-Command go -ErrorAction SilentlyContinue
if ($goCmd) { $go = $goCmd.Source }
if (-not $go) {
    $candidate = 'C:\Program Files\Go\bin\go.exe'
    if (Test-Path $candidate) { $go = $candidate }
}
if (-not $go) { throw 'Go not found: add Go to PATH or install to C:\Program Files\Go' }

function Normalize-Repo([string]$url) {
    if (-not $url) { return '' }
    $u = $url.Trim()
    if ($u -match '^git@github\.com:(.+?)(\.git)?/?$') { return ($Matches[1] -replace '\.git$', '') }
    if ($u -match '^(?:https?|ssh|git)://(?:[^@/]+@)?github\.com(?::\d+)?/(.+?)(\.git)?/?$') { return ($Matches[1] -replace '\.git$', '') }
    if ($u -match '^github\.com/(.+?)(\.git)?/?$') { return ($Matches[1] -replace '\.git$', '') }
    if ($u -match '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(\.git)?$') { return ($u -replace '\.git$', '') }
    return ''
}

$originUrl = ''
try { $originUrl = ((git remote get-url origin 2>$null) | Select-Object -First 1) } catch {}
$upstreamUrl = ''
try { $upstreamUrl = ((git remote get-url upstream 2>$null) | Select-Object -First 1) } catch {}

$repo = ''
if ($env:ARES_GITHUB_REPO) { $repo = Normalize-Repo $env:ARES_GITHUB_REPO } else { $repo = Normalize-Repo $originUrl }
$upstream = ''
if ($env:ARES_UPSTREAM_REPO) { $upstream = Normalize-Repo $env:ARES_UPSTREAM_REPO } else { $upstream = Normalize-Repo $upstreamUrl }

$commit = ''
try { $commit = ((git rev-parse --short HEAD 2>$null) | Select-Object -First 1) } catch {}
$version = ''
try { $version = ((git describe --tags --always 2>$null) | Select-Object -First 1) } catch {}
if (-not $version) { $version = 'dev' }

$goArch = ''
try { $goArch = ((& $go env GOARCH 2>$null) | Select-Object -First 1).Trim() } catch {}
if (-not $goArch) { $goArch = 'amd64' }
$syso = Join-Path $root "cmd\ares\rsrc_windows_$goArch.syso"
& $go run ./scripts/winres "-arch=$goArch" "-version=$version" "-commit=$commit" "-out=$syso"
if ($LASTEXITCODE -ne 0) { throw "winres failed ($LASTEXITCODE)" }

$ldflags = @('-s', '-w')
if ($repo) { $ldflags += "-X ares/internal/buildinfo.Repository=$repo" }
if ($upstream) { $ldflags += "-X ares/internal/buildinfo.Upstream=$upstream" }
$ldflags += "-X ares/internal/buildinfo.Version=$version"
if ($commit) { $ldflags += "-X ares/internal/buildinfo.Commit=$commit" }

$binDir = Join-Path $root 'bin'
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
$out = Join-Path $binDir 'ares.exe'
& $go build -ldflags ($ldflags -join ' ') -o $out ./cmd/ares
if ($LASTEXITCODE -ne 0) { throw "go build failed ($LASTEXITCODE)" }

try {
    $vi = (Get-Item $out).VersionInfo
    Write-Host "FileVersion: $($vi.FileVersion) | ProductVersion: $($vi.ProductVersion) | $($vi.FileDescription)"
} catch {}

$repoShown = if ($repo) { $repo } else { '(not defined)' }
$upShown = if ($upstream) { $upstream } else { '(not set)' }
Write-Host "Built: $out"
Write-Host "Version: $version | Commit: $commit | Repository: $repoShown | Upstream: $upShown"
