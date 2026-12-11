#!/usr/bin/env pwsh
<#
.SYNOPSIS
    Builds (if needed) and launches the Fibonacci Web Cockpit on 127.0.0.1.
.DESCRIPTION
    Local-first launcher for cockpit/ (strict 0 CU by default, loopback only).
    Compatible with Windows PowerShell 5.1 and PowerShell 7+. Pure 7-bit ASCII.
.PARAMETER Port
    Local TCP port on 127.0.0.1 (default: 8765; 0 selects an ephemeral port).
.PARAMETER NoOpen
    Do not open the default Web browser automatically on startup.
.PARAMETER Dev
    Enable opt-in Vite dev mode (--dev + --dev-origin).
.PARAMETER Store
    Persistence backend: jsonl (default) or sqlite.
.PARAMETER Build
    Build UI (if missing or stale) and Go binary (embed_ui), then exit without launching.
.PARAMETER Rebuild
    Force a fresh rebuild of both the frontend UI and the Go binary.
.PARAMETER DataDir
    Optional override for the cockpit data directory (.cockpit-data by default).
.PARAMETER DevOrigin
    Allowed Vite dev origin when -Dev is set (default: http://127.0.0.1:5173).
#>
[CmdletBinding()]
param(
    [int]$Port = 8765,

    [switch]$NoOpen,

    [switch]$Dev,

    [ValidateSet('jsonl', 'sqlite')]
    [string]$Store = 'jsonl',

    [switch]$Build,

    [switch]$Rebuild,

    [string]$DataDir = '',

    [string]$DevOrigin = 'http://127.0.0.1:5173'
)

try {
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
} catch {
    # Non-interactive host without console handle: ignore.
}
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if ($Port -lt 0 -or $Port -gt 65535) {
    Write-Host "ERROR: -Port must be in [0, 65535], got $Port." -ForegroundColor Red
    exit 2
}

$RepoRoot = Split-Path -Parent $PSScriptRoot
$CockpitDir = Join-Path $RepoRoot 'cockpit'
$WebDir = Join-Path $CockpitDir 'web'
$DistIndex = Join-Path (Join-Path $WebDir 'dist') 'index.html'
$BuildDir = Join-Path $CockpitDir 'build'
$BinPath = Join-Path $BuildDir 'cockpit.exe'

if (-not (Test-Path (Join-Path $CockpitDir 'go.mod'))) {
    Write-Host "ERROR: cockpit Go module not found in $CockpitDir (go.mod missing)." -ForegroundColor Red
    exit 1
}

function Test-GoVersionAtLeast126 {
    param([string]$VersionText)
    if ([string]::IsNullOrWhiteSpace($VersionText)) {
        return $false
    }
    if ($VersionText -match '^go(\d+)\.(\d+)') {
        $major = [int]$Matches[1]
        $minor = [int]$Matches[2]
        if ($major -gt 1) {
            return $true
        }
        if ($major -eq 1 -and $minor -ge 26) {
            return $true
        }
    }
    return $false
}

function Test-NewerFileExists {
    param(
        [string]$RootDir,
        [datetime]$RefTime,
        [string[]]$Extensions
    )
    if (-not (Test-Path $RootDir)) {
        return $false
    }
    $files = Get-ChildItem -Path $RootDir -Recurse -File -ErrorAction SilentlyContinue
    foreach ($f in $files) {
        if ($f.FullName -match '\\(node_modules|dist|build|\.cockpit-data)\\') {
            continue
        }
        if ($Extensions.Count -gt 0) {
            $ext = $f.Extension.ToLowerInvariant()
            if ($Extensions -notcontains $ext) {
                continue
            }
        }
        if ($f.LastWriteTimeUtc -gt $RefTime) {
            return $true
        }
    }
    return $false
}

$goCmd = Get-Command go -ErrorAction SilentlyContinue
if ($null -eq $goCmd) {
    Write-Host "ERROR: 'go' executable not found in PATH (Go 1.26+ required)." -ForegroundColor Red
    exit 1
}

$goVersion = (& go env GOVERSION 2>$null)
if (-not (Test-GoVersionAtLeast126 -VersionText $goVersion)) {
    Write-Host "ERROR: Go 1.26+ required, found '$goVersion'." -ForegroundColor Red
    exit 1
}

# Step 1: Build frontend UI (cockpit/web/dist/index.html) when missing, stale, or -Rebuild.
$needUiBuild = $false
if (-not $Dev) {
    if ($Rebuild) {
        $needUiBuild = $true
    } elseif (-not (Test-Path $DistIndex)) {
        $needUiBuild = $true
    } else {
        $distMtime = (Get-Item $DistIndex).LastWriteTimeUtc
        $srcDir = Join-Path $WebDir 'src'
        if (Test-NewerFileExists -RootDir $srcDir -RefTime $distMtime -Extensions @('.ts', '.tsx', '.css', '.html')) {
            $needUiBuild = $true
        } else {
            $rootUiFiles = @('index.html', 'package.json', 'vite.config.ts')
            foreach ($rf in $rootUiFiles) {
                $rfPath = Join-Path $WebDir $rf
                if ((Test-Path $rfPath) -and ((Get-Item $rfPath).LastWriteTimeUtc -gt $distMtime)) {
                    $needUiBuild = $true
                    break
                }
            }
        }
    }
}

if ($needUiBuild) {
    $npmCmd = Get-Command npm -ErrorAction SilentlyContinue
    if ($null -eq $npmCmd) {
        Write-Host "ERROR: 'npm' executable not found in PATH (required to build cockpit/web)." -ForegroundColor Red
        exit 1
    }
    Write-Host "[cockpit] Building frontend UI in $WebDir ..." -ForegroundColor Cyan
    Push-Location $WebDir
    try {
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try {
            if (-not (Test-Path (Join-Path $WebDir 'node_modules'))) {
                $global:LASTEXITCODE = 0
                & npm install
                if ($LASTEXITCODE -ne 0) {
                    Write-Host "ERROR: npm install failed (exit $LASTEXITCODE)." -ForegroundColor Red
                    exit $LASTEXITCODE
                }
            }
            $global:LASTEXITCODE = 0
            & npm run build
            if ($LASTEXITCODE -ne 0) {
                Write-Host "ERROR: npm run build failed (exit $LASTEXITCODE)." -ForegroundColor Red
                exit $LASTEXITCODE
            }
        } finally {
            $ErrorActionPreference = $prevEap
        }
    } finally {
        Pop-Location
    }
}

# Step 2: Build Go binary (cockpit/build/cockpit.exe) with -tags embed_ui -trimpath.
$needGoBuild = $false
if ($Rebuild -or $Build) {
    $needGoBuild = $true
} elseif (-not (Test-Path $BinPath)) {
    $needGoBuild = $true
} else {
    $binMtime = (Get-Item $BinPath).LastWriteTimeUtc
    if (Test-NewerFileExists -RootDir $CockpitDir -RefTime $binMtime -Extensions @('.go')) {
        $needGoBuild = $true
    } elseif ((Test-Path $DistIndex) -and ((Get-Item $DistIndex).LastWriteTimeUtc -gt $binMtime)) {
        $needGoBuild = $true
    }
}

if ($needGoBuild) {
    if (-not (Test-Path $BuildDir)) {
        New-Item -ItemType Directory -Path $BuildDir -Force | Out-Null
    }
    $buildTags = if ($Dev -and (-not (Test-Path $DistIndex))) { '' } else { 'embed_ui' }
    Write-Host "[cockpit] Building $BinPath ($goVersion, tags='$buildTags') ..." -ForegroundColor Cyan

    $gitVersion = 'dev'
    $gitCommit = 'unknown'
    $gitCmd = Get-Command git -ErrorAction SilentlyContinue
    if ($null -ne $gitCmd) {
        $prevGitEap = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try {
            $global:LASTEXITCODE = 0
            $desc = (& git -C $RepoRoot describe --tags --always --dirty 2>$null)
            if (($LASTEXITCODE -eq 0) -and (-not [string]::IsNullOrWhiteSpace($desc))) {
                $gitVersion = ([string]$desc).Trim()
            }
            $global:LASTEXITCODE = 0
            $rev = (& git -C $RepoRoot rev-parse --short HEAD 2>$null)
            if (($LASTEXITCODE -eq 0) -and (-not [string]::IsNullOrWhiteSpace($rev))) {
                $gitCommit = ([string]$rev).Trim()
            }
        } finally {
            $ErrorActionPreference = $prevGitEap
        }
    }
    $ldFlags = "-s -w -X main.Version=$gitVersion -X main.Commit=$gitCommit"

    $goBuildArgs = New-Object System.Collections.ArrayList
    [void]$goBuildArgs.Add('build')
    if (-not [string]::IsNullOrWhiteSpace($buildTags)) {
        [void]$goBuildArgs.Add('-tags')
        [void]$goBuildArgs.Add($buildTags)
    }
    [void]$goBuildArgs.Add('-trimpath')
    [void]$goBuildArgs.Add('-ldflags')
    [void]$goBuildArgs.Add($ldFlags)
    [void]$goBuildArgs.Add('-o')
    [void]$goBuildArgs.Add($BinPath)
    [void]$goBuildArgs.Add('./cmd/cockpit')

    Push-Location $CockpitDir
    try {
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try {
            $global:LASTEXITCODE = 0
            & go @goBuildArgs
            if ($LASTEXITCODE -ne 0) {
                Write-Host "ERROR: go build failed (exit $LASTEXITCODE)." -ForegroundColor Red
                exit $LASTEXITCODE
            }
        } finally {
            $ErrorActionPreference = $prevEap
        }
    } finally {
        Pop-Location
    }
}

if ($Build) {
    Write-Host "[cockpit] Build complete: $BinPath" -ForegroundColor Green
    exit 0
}

# Step 3: Launch local loopback server (127.0.0.1:<Port>, 0 CU by default).
$runArgs = New-Object System.Collections.ArrayList
[void]$runArgs.Add('--port')
[void]$runArgs.Add([string]$Port)
[void]$runArgs.Add('--root')
[void]$runArgs.Add($RepoRoot)
[void]$runArgs.Add('--store')
[void]$runArgs.Add($Store)
if ($NoOpen) {
    [void]$runArgs.Add('--no-open')
}
if ($Dev) {
    [void]$runArgs.Add('--dev')
    [void]$runArgs.Add('--dev-origin')
    [void]$runArgs.Add($DevOrigin)
}
if (-not [string]::IsNullOrWhiteSpace($DataDir)) {
    [void]$runArgs.Add('--data-dir')
    [void]$runArgs.Add($DataDir)
}

Write-Host "========================================================================" -ForegroundColor Cyan
Write-Host " Fibonacci Web Cockpit (127.0.0.1:$Port | 0 CU local default | store=$Store)" -ForegroundColor Cyan
Write-Host "========================================================================" -ForegroundColor Cyan

$exitCode = 1
Push-Location $RepoRoot
try {
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $global:LASTEXITCODE = 0
        & $BinPath @runArgs
        $exitCode = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prevEap
    }
} finally {
    Pop-Location
}

exit $exitCode
