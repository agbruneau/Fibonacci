#!/usr/bin/env pwsh
<#
.SYNOPSIS
    Runs the consolidated test suite for the Fibonacci monorepo (FibCPU, FibPolyglotte, FibGPU, FibCPUGPU).
.DESCRIPTION
    Executes the local Go tests/ module only (strict 0 CU guarantee, no Google Colab calls).
    Compatible with Windows PowerShell 5.1 and PowerShell 7+. Pure 7-bit ASCII.
.PARAMETER Tier
    High-value test tier: standard (default), high, extreme, or ultra.
.PARAMETER Package
    Go package pattern to execute inside tests/ (default: ./...).
.PARAMETER Short
    Passes -short to go test for a fast smoke run.
.PARAMETER NoBuild
    Sets FIB_AUTO_BUILD=0 to reuse existing compiled binaries.
.PARAMETER Report
    Optional report file path (JSON/Markdown) passed via FIB_REPORT_PATH.
.PARAMETER Filter
    Optional regular expression passed to go test -run.
#>
[CmdletBinding()]
param(
    [ValidateSet('standard', 'high', 'extreme', 'ultra')]
    [string]$Tier = 'standard',

    [string]$Package = './...',

    [switch]$Short,

    [switch]$NoBuild,

    [string]$Report = '',

    [string]$Filter = ''
)

try {
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
} catch {
    # Non-interactive host without console handle: ignore.
}
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot
$TestsDir = Join-Path $RepoRoot 'tests'

if (-not (Test-Path (Join-Path $TestsDir 'go.mod'))) {
    Write-Host "ERROR: Go module not found in $TestsDir (go.mod missing)." -ForegroundColor Red
    exit 1
}

$goCmd = Get-Command go -ErrorAction SilentlyContinue
if ($null -eq $goCmd) {
    Write-Host "ERROR: 'go' tool not found in PATH (Go 1.26+ required)." -ForegroundColor Red
    exit 1
}

switch ($Tier) {
    'standard' { $Timeout = '5m' }
    'high'     { $Timeout = '15m' }
    'extreme'  { $Timeout = '30m' }
    'ultra'    { $Timeout = '45m' }
    default    { $Timeout = '5m' }
}

# Resolve a relative report path against the caller working directory.
$ResolvedReport = ''
if (-not [string]::IsNullOrWhiteSpace($Report)) {
    if ([System.IO.Path]::IsPathRooted($Report)) {
        $ResolvedReport = [System.IO.Path]::GetFullPath($Report)
    } else {
        $ResolvedReport = [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $Report))
    }
}

# Save environment variables to restore them on exit.
$hadTier = Test-Path Env:FIB_TEST_TIER
$prevTier = if ($hadTier) { $env:FIB_TEST_TIER } else { $null }
$hadAutoBuild = Test-Path Env:FIB_AUTO_BUILD
$prevAutoBuild = if ($hadAutoBuild) { $env:FIB_AUTO_BUILD } else { $null }
$hadReport = Test-Path Env:FIB_REPORT_PATH
$prevReport = if ($hadReport) { $env:FIB_REPORT_PATH } else { $null }

$exitCode = 1

try {
    $env:FIB_TEST_TIER = $Tier
    if ($NoBuild) {
        $env:FIB_AUTO_BUILD = '0'
    } elseif (-not $hadAutoBuild -or [string]::IsNullOrWhiteSpace($env:FIB_AUTO_BUILD)) {
        $env:FIB_AUTO_BUILD = '1'
    }

    if (-not [string]::IsNullOrWhiteSpace($ResolvedReport)) {
        $env:FIB_REPORT_PATH = $ResolvedReport
    }

    $goVersion = (& go env GOVERSION 2>$null)
    if ([string]::IsNullOrWhiteSpace($goVersion)) {
        $goVersion = 'unknown'
    }

    $reportDisplay = if (Test-Path Env:FIB_REPORT_PATH) { $env:FIB_REPORT_PATH } else { '(disabled)' }
    $filterDisplay = if (-not [string]::IsNullOrWhiteSpace($Filter)) { $Filter } else { '(none)' }
    $shortDisplay = if ($Short) { 'yes (-short)' } else { 'no' }

    Write-Host "========================================================================" -ForegroundColor Cyan
    Write-Host " Fibonacci Consolidated Test Suite (FibCPU/FibPolyglotte/FibGPU/FibCPUGPU)" -ForegroundColor Cyan
    Write-Host "------------------------------------------------------------------------" -ForegroundColor Cyan
    Write-Host " 0 CU Guarantee  : 100% local execution (no Google Colab calls)" -ForegroundColor Green
    Write-Host " Tier            : $Tier (timeout $Timeout)"
    Write-Host " Go              : $goVersion"
    Write-Host " Package         : $Package | Short : $shortDisplay | Filter : $filterDisplay"
    Write-Host " FIB_TEST_TIER   : $($env:FIB_TEST_TIER)"
    Write-Host " FIB_AUTO_BUILD  : $($env:FIB_AUTO_BUILD)"
    Write-Host " FIB_REPORT_PATH : $reportDisplay"
    Write-Host "========================================================================" -ForegroundColor Cyan

    $goArgs = New-Object System.Collections.ArrayList
    [void]$goArgs.Add('test')
    [void]$goArgs.Add('-v')
    [void]$goArgs.Add('-count=1')
    [void]$goArgs.Add('-timeout')
    [void]$goArgs.Add($Timeout)
    if ($Short) {
        [void]$goArgs.Add('-short')
    }
    if (-not [string]::IsNullOrWhiteSpace($Filter)) {
        [void]$goArgs.Add('-run')
        [void]$goArgs.Add($Filter)
    }
    [void]$goArgs.Add($Package)

    Push-Location $TestsDir
    try {
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try {
            $global:LASTEXITCODE = 0
            & go @goArgs
            $exitCode = $LASTEXITCODE
        } finally {
            $ErrorActionPreference = $prevEap
        }
    } finally {
        Pop-Location
    }
} finally {
    if ($hadTier) {
        $env:FIB_TEST_TIER = $prevTier
    } else {
        Remove-Item Env:FIB_TEST_TIER -ErrorAction SilentlyContinue
    }
    if ($hadAutoBuild) {
        $env:FIB_AUTO_BUILD = $prevAutoBuild
    } else {
        Remove-Item Env:FIB_AUTO_BUILD -ErrorAction SilentlyContinue
    }
    if ($hadReport) {
        $env:FIB_REPORT_PATH = $prevReport
    } else {
        Remove-Item Env:FIB_REPORT_PATH -ErrorAction SilentlyContinue
    }
}

exit $exitCode
