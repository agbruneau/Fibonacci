#!/usr/bin/env pwsh
<#
.SYNOPSIS
    Lance la suite de tests consolidée du monorepo Fibonacci (FibCPU, FibPolyglotte, FibGPU).
.DESCRIPTION
    Exécute le module Go tests/ en local uniquement (garantie stricte 0 CU, aucun appel Google Colab).
    Compatible Windows PowerShell 5.1 et PowerShell 7+.
.PARAMETER Tier
    Palier de tests hautes valeurs : standard (défaut), high ou extreme.
.PARAMETER Package
    Paquet Go à exécuter dans tests/ (défaut : ./...).
.PARAMETER Short
    Transmet -short à go test pour un passage rapide.
.PARAMETER NoBuild
    Définit FIB_AUTO_BUILD=0 afin d'éviter la recompilation automatique des binaires.
.PARAMETER Report
    Chemin optionnel du rapport (JSON/Markdown) transmis via FIB_REPORT_PATH.
.PARAMETER Filter
    Expression régulière optionnelle transmise à go test -run.
#>
[CmdletBinding()]
param(
    [ValidateSet('standard', 'high', 'extreme')]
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
    # Hôte non interactif sans handle console : ignorer.
}
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot
$TestsDir = Join-Path $RepoRoot 'tests'

if (-not (Test-Path (Join-Path $TestsDir 'go.mod'))) {
    Write-Host "ERREUR : module Go introuvable dans $TestsDir (go.mod absent)." -ForegroundColor Red
    exit 1
}

$goCmd = Get-Command go -ErrorAction SilentlyContinue
if ($null -eq $goCmd) {
    Write-Host "ERREUR : outil 'go' introuvable dans PATH (Go 1.26+ requis)." -ForegroundColor Red
    exit 1
}

switch ($Tier) {
    'standard' { $Timeout = '5m' }
    'high'     { $Timeout = '15m' }
    'extreme'  { $Timeout = '30m' }
    default    { $Timeout = '5m' }
}

# Résoudre un chemin de rapport relatif par rapport au répertoire courant de l'appelant.
$ResolvedReport = ''
if (-not [string]::IsNullOrWhiteSpace($Report)) {
    if ([System.IO.Path]::IsPathRooted($Report)) {
        $ResolvedReport = [System.IO.Path]::GetFullPath($Report)
    } else {
        $ResolvedReport = [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $Report))
    }
}

# Sauvegarder l'état des variables d'environnement pour les restaurer en sortie.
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
        $goVersion = 'inconnu'
    }

    $reportDisplay = if (Test-Path Env:FIB_REPORT_PATH) { $env:FIB_REPORT_PATH } else { '(désactivé)' }
    $filterDisplay = if (-not [string]::IsNullOrWhiteSpace($Filter)) { $Filter } else { '(aucun)' }
    $shortDisplay = if ($Short) { 'oui (-short)' } else { 'non' }

    Write-Host "========================================================================" -ForegroundColor Cyan
    Write-Host " Suite de tests consolidée Fibonacci (FibCPU / FibPolyglotte / FibGPU)" -ForegroundColor Cyan
    Write-Host "------------------------------------------------------------------------" -ForegroundColor Cyan
    Write-Host " Garantie 0 CU   : exécution 100 % locale (aucun appel Google Colab)" -ForegroundColor Green
    Write-Host " Palier (tier)   : $Tier (timeout $Timeout)"
    Write-Host " Go              : $goVersion"
    Write-Host " Paquet          : $Package | Short : $shortDisplay | Filtre : $filterDisplay"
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
