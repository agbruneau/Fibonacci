#!/usr/bin/env pwsh
# check.ps1 - Monorepo quality gate for Fib (Windows PowerShell 5.1 and pwsh).
#
# Steps (stop at first failure):
#   1. Verify CPU, GPU, Colab, and Cockpit scripts/tools.env 4-way pin sync (GOLANGCI_LINT, GOVULNCHECK)
#   2. Verify relative Markdown links in root *.md files
#   3. Run CPU/scripts/check.ps1
#   4. Run GPU/scripts/check.ps1
#   5. Run Colab/scripts/check.ps1 (0 CU)
#   6. Run Cockpit/scripts/check.ps1 (0 CU, full Go + web + E2E)
#   7. Run scripts/test-interop.ps1
#
# -RootOnly: run only steps 1 and 2 (monorepo root hygiene checks).

param(
    [switch]$RootOnly
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Read-ToolsEnv {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) {
        throw "FAIL: missing tools.env file: $Path"
    }
    $map = @{}
    foreach ($line in @(Get-Content -LiteralPath $Path)) {
        if ($line -match '^\s*([A-Z_][A-Z0-9_]*)=(.+?)\s*$') {
            $map[$Matches[1]] = $Matches[2]
        }
    }
    return $map
}

function Test-ToolsEnvSync {
    Write-Step "1. tools.env synchronization (CPU vs GPU vs Colab vs Cockpit)"
    $cpuEnv = Read-ToolsEnv (Join-Path $RepoRoot 'CPU\scripts\tools.env')
    $gpuEnv = Read-ToolsEnv (Join-Path $RepoRoot 'GPU\scripts\tools.env')
    $colabEnv = Read-ToolsEnv (Join-Path $RepoRoot 'Colab\scripts\tools.env')
    $cockpitEnv = Read-ToolsEnv (Join-Path $RepoRoot 'Cockpit\scripts\tools.env')

    foreach ($key in @('GOLANGCI_LINT', 'GOVULNCHECK')) {
        if (-not $cpuEnv.ContainsKey($key)) {
            throw "FAIL: $key missing from CPU/scripts/tools.env"
        }
        if (-not $gpuEnv.ContainsKey($key)) {
            throw "FAIL: $key missing from GPU/scripts/tools.env"
        }
        if (-not $colabEnv.ContainsKey($key)) {
            throw "FAIL: $key missing from Colab/scripts/tools.env"
        }
        if (-not $cockpitEnv.ContainsKey($key)) {
            throw "FAIL: $key missing from Cockpit/scripts/tools.env"
        }
        if ($cpuEnv[$key] -ne $gpuEnv[$key]) {
            throw "FAIL: $key mismatch between CPU/scripts/tools.env ($($cpuEnv[$key])) and GPU/scripts/tools.env ($($gpuEnv[$key]))"
        }
        if ($cpuEnv[$key] -ne $colabEnv[$key]) {
            throw "FAIL: $key mismatch between CPU/scripts/tools.env ($($cpuEnv[$key])) and Colab/scripts/tools.env ($($colabEnv[$key]))"
        }
        if ($cpuEnv[$key] -ne $cockpitEnv[$key]) {
            throw "FAIL: $key mismatch between CPU/scripts/tools.env ($($cpuEnv[$key])) and Cockpit/scripts/tools.env ($($cockpitEnv[$key]))"
        }
        Write-Host "  $key = $($cpuEnv[$key])"
    }
    Write-Host "OK: tools.env pins synchronized (4-way: CPU, GPU, Colab, Cockpit)" -ForegroundColor Green
}

function Test-RootMarkdownLinks {
    Write-Step "2. root Markdown relative links"
    $mdFiles = @(Get-ChildItem -LiteralPath $RepoRoot -Filter '*.md' -File)
    if ($mdFiles.Count -eq 0) {
        throw "FAIL: no root *.md files found in $RepoRoot"
    }

    $linkRegex = [regex]'\]\(([^)#\s]+)(?:#[^)\s]*)?\)'
    $checked = 0
    $broken = New-Object System.Collections.Generic.List[string]

    foreach ($file in $mdFiles) {
        $inFence = $false
        $lineNo = 0
        foreach ($line in @(Get-Content -LiteralPath $file.FullName)) {
            $lineNo++
            $trimmed = $line.Trim()
            if ($trimmed.StartsWith('```', [System.StringComparison]::Ordinal) -or $trimmed.StartsWith('~~~', [System.StringComparison]::Ordinal)) {
                $inFence = -not $inFence
                continue
            }
            if ($inFence) {
                continue
            }
            foreach ($m in $linkRegex.Matches($line)) {
                $target = $m.Groups[1].Value
                if ($target.StartsWith('http://', [System.StringComparison]::OrdinalIgnoreCase) -or
                    $target.StartsWith('https://', [System.StringComparison]::OrdinalIgnoreCase) -or
                    $target.StartsWith('mailto:', [System.StringComparison]::OrdinalIgnoreCase) -or
                    $target.StartsWith('#', [System.StringComparison]::Ordinal)) {
                    continue
                }
                $checked++
                $relPath = $target.Replace('/', '\')
                $resolved = Join-Path $file.DirectoryName $relPath
                if (-not (Test-Path -LiteralPath $resolved)) {
                    $broken.Add(("{0}:{1} broken relative Markdown link '{2}'" -f $file.Name, $lineNo, $target))
                }
            }
        }
    }

    if ($checked -eq 0) {
        throw "FAIL: no relative Markdown links found in root *.md files"
    }
    if ($broken.Count -gt 0) {
        foreach ($msg in $broken) {
            Write-Host "FAIL: $msg" -ForegroundColor Red
        }
        throw "FAIL: $($broken.Count) broken relative Markdown link(s) in root *.md"
    }
    Write-Host "OK: root Markdown links ($checked relative links verified)" -ForegroundColor Green
}

function Invoke-SubScript {
    param(
        [string]$Label,
        [string]$ScriptPath
    )
    Write-Step $Label
    $shellExe = [System.Diagnostics.Process]::GetCurrentProcess().MainModule.FileName
    $global:LASTEXITCODE = 0
    & $shellExe -NoProfile -ExecutionPolicy Bypass -File $ScriptPath
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: $Label (exit $LASTEXITCODE)"
    }
    Write-Host "OK: $Label" -ForegroundColor Green
}

$exitCode = 0
try {
    Test-ToolsEnvSync
    Test-RootMarkdownLinks

    if ($RootOnly) {
        Write-Host ""
        Write-Host "Overall: PASS (root-only)" -ForegroundColor Green
        exit 0
    }

    Invoke-SubScript -Label "3. CPU/scripts/check.ps1" -ScriptPath (Join-Path $RepoRoot 'CPU\scripts\check.ps1')
    Invoke-SubScript -Label "4. GPU/scripts/check.ps1" -ScriptPath (Join-Path $RepoRoot 'GPU\scripts\check.ps1')
    Invoke-SubScript -Label "5. Colab/scripts/check.ps1 (0 CU)" -ScriptPath (Join-Path $RepoRoot 'Colab\scripts\check.ps1')
    Invoke-SubScript -Label "6. Cockpit/scripts/check.ps1 (0 CU)" -ScriptPath (Join-Path $RepoRoot 'Cockpit\scripts\check.ps1')
    Invoke-SubScript -Label "7. scripts/test-interop.ps1" -ScriptPath (Join-Path $RepoRoot 'scripts\test-interop.ps1')

    Write-Host ""
    Write-Host "================ monorepo summary ================"
    Write-Host "tools.env sync (4-way):  PASS"
    Write-Host "root markdown links:     PASS"
    Write-Host "CPU/ gate:               PASS"
    Write-Host "GPU/ gate:               PASS"
    Write-Host "Colab/ gate (0 CU):      PASS"
    Write-Host "Cockpit/ gate (0 CU):    PASS"
    Write-Host "FIBC v1 & sci interop:   PASS"
    Write-Host "=================================================="
    Write-Host "Overall: PASS" -ForegroundColor Green
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    $exitCode = 1
}

exit $exitCode
