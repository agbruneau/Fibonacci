#!/usr/bin/env pwsh
# check.ps1 - Monorepo quality gate for Fib (Windows PowerShell 5.1 and pwsh).
#
# Steps (stop at first failure):
#   1. Verify CPU, GPU, Colab, and Cockpit scripts/tools.env 4-way pin sync (GOLANGCI_LINT, GOVULNCHECK)
#   2. Verify relative Markdown links in root *.md files
#   3. Run scripts/verify_docs.go (doc<->code AST invariants + 7/7 --self-test), scripts/verify_invariants.go, and formal/smt/gen_smt.go --check
#   4. Run CPU/scripts/check.ps1
#   5. Run GPU/scripts/check.ps1
#   6. Run Colab/scripts/check.ps1 (0 CU)
#   7. Run Cockpit/scripts/check.ps1 (0 CU, full Go + web + E2E)
#   8. Run scripts/test-interop.ps1
#   9. Run formal/scripts/verify-formal.ps1 when pinned Z3/TLC tools are bootstrapped (or always with -RequireFormal)
#
# -RootOnly: run only steps 1, 2, and 3 (monorepo root hygiene + verify_docs + gen_smt AST lock).
# -RequireFormal: fail if pinned Z3/TLC formal tools are not bootstrapped instead of reporting SKIP.

param(
    [switch]$RootOnly,
    [switch]$RequireFormal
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
                $decodedTarget = [System.Uri]::UnescapeDataString($target)
                $relPath = $decodedTarget.Replace('/', '\')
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

function Get-GoVersion {
    param([string]$Version)
    $inv = [System.Globalization.CultureInfo]::InvariantCulture
    if ($Version -match '^go(\d+)\.(\d+)(?:\.(\d+))?') {
        $major = [int]::Parse($Matches[1], $inv)
        $minor = [int]::Parse($Matches[2], $inv)
        $patch = if ($Matches.ContainsKey(3) -and -not [string]::IsNullOrEmpty($Matches[3])) {
            [int]::Parse($Matches[3], $inv)
        } else {
            0
        }
        return [version]::new($major, $minor, $patch)
    }
    return $null
}

function Test-GoVersionGe26 {
    param([string]$Version)
    $ver = Get-GoVersion $Version
    if ($null -eq $ver) { return $false }
    return ($ver.Major -gt 1) -or ($ver.Major -eq 1 -and $ver.Minor -ge 26)
}

function Initialize-GoToolchain {
    $goCmd = Get-Command go -ErrorAction SilentlyContinue
    if ($null -ne $goCmd) {
        $curVer = (& { $env:GOTOOLCHAIN = 'local'; go env GOVERSION 2>$null })
        if ($LASTEXITCODE -eq 0 -and (Test-GoVersionGe26 $curVer)) {
            return
        }
    }

    $gopathVal = (& { $env:GOTOOLCHAIN = 'local'; go env GOPATH 2>$null })
    if ([string]::IsNullOrWhiteSpace($gopathVal)) {
        $gopathVal = Join-Path $HOME 'go'
    }

    $candidates = @()
    $sdkRoot = Join-Path $HOME 'sdk'
    if (Test-Path -LiteralPath $sdkRoot) {
        $candidates += Get-ChildItem -LiteralPath $sdkRoot -Filter 'go*' -Directory -ErrorAction SilentlyContinue |
            ForEach-Object { Join-Path $_.FullName 'bin\go.exe' }
    }
    $modRoot = Join-Path $gopathVal 'pkg\mod\golang.org'
    if (Test-Path -LiteralPath $modRoot) {
        $candidates += Get-ChildItem -LiteralPath $modRoot -Filter 'toolchain@v0.0.1-go*.windows-*' -Directory -ErrorAction SilentlyContinue |
            ForEach-Object { Join-Path $_.FullName 'bin\go.exe' }
    }

    $bestBin = $null
    $bestVer = $null
    foreach ($cand in $candidates) {
        if (-not (Test-Path -LiteralPath $cand)) { continue }
        $candVerStr = (& { $env:GOTOOLCHAIN = 'local'; & $cand env GOVERSION 2>$null })
        if ($LASTEXITCODE -eq 0 -and (Test-GoVersionGe26 $candVerStr)) {
            $candVer = Get-GoVersion $candVerStr
            if ($null -eq $bestVer -or $candVer -gt $bestVer) {
                $bestVer = $candVer
                $bestBin = $cand
            }
        }
    }

    if ($null -ne $bestBin) {
        $env:PATH = "$(Split-Path -Parent $bestBin);$env:PATH"
        return
    }

    throw "FAIL: Go >= 1.26 toolchain not found on PATH or under $modRoot"
}

function Invoke-VerifyDocs {
    Write-Step "3. verify_docs (7/7 + --self-test), verify_invariants, and formal/smt/gen_smt.go --check"
    Initialize-GoToolchain
    $verifyScript = Join-Path $RepoRoot 'scripts\verify_docs.go'
    $invariantsScript = Join-Path $RepoRoot 'scripts\verify_invariants.go'
    $genSmtScript = Join-Path $RepoRoot 'formal\smt\gen_smt.go'
    $hadToolchain = Test-Path Env:GOTOOLCHAIN
    $prevToolchain = if ($hadToolchain) { $env:GOTOOLCHAIN } else { $null }
    try {
        $env:GOTOOLCHAIN = 'local'
        $global:LASTEXITCODE = 0
        & go run $verifyScript
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: verify_docs.go exited $LASTEXITCODE"
        }
        $global:LASTEXITCODE = 0
        & go run $verifyScript --self-test
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: verify_docs.go --self-test exited $LASTEXITCODE"
        }
        $global:LASTEXITCODE = 0
        & go run $invariantsScript --module all
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: verify_invariants.go --module all exited $LASTEXITCODE"
        }
        $global:LASTEXITCODE = 0
        & go run $invariantsScript --module all --self-test
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: verify_invariants.go --module all --self-test exited $LASTEXITCODE"
        }
        $global:LASTEXITCODE = 0
        & go run $genSmtScript --check
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: formal/smt/gen_smt.go --check exited $LASTEXITCODE"
        }
    } finally {
        if ($hadToolchain) {
            $env:GOTOOLCHAIN = $prevToolchain
        } else {
            Remove-Item Env:GOTOOLCHAIN -ErrorAction SilentlyContinue
        }
    }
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
    Invoke-VerifyDocs

    if ($RootOnly) {
        Write-Host ""
        Write-Host "Overall: PASS (root-only)" -ForegroundColor Green
        exit 0
    }

    Invoke-SubScript -Label "4. CPU/scripts/check.ps1" -ScriptPath (Join-Path $RepoRoot 'CPU\scripts\check.ps1')
    Invoke-SubScript -Label "5. GPU/scripts/check.ps1" -ScriptPath (Join-Path $RepoRoot 'GPU\scripts\check.ps1')
    Invoke-SubScript -Label "6. Colab/scripts/check.ps1 (0 CU)" -ScriptPath (Join-Path $RepoRoot 'Colab\scripts\check.ps1')
    Invoke-SubScript -Label "7. Cockpit/scripts/check.ps1 (0 CU)" -ScriptPath (Join-Path $RepoRoot 'Cockpit\scripts\check.ps1')
    Invoke-SubScript -Label "8. scripts/test-interop.ps1" -ScriptPath (Join-Path $RepoRoot 'scripts\test-interop.ps1')

    $formalStatus = 'SKIP (tools not bootstrapped)'
    $toolsRoot = if (-not [string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) { Join-Path $env:LOCALAPPDATA 'fib-formal-tools' } else { '' }
    $hasFormalTools = (-not [string]::IsNullOrWhiteSpace($toolsRoot)) -and
        (Test-Path -LiteralPath (Join-Path $toolsRoot 'z3\bin\z3.exe')) -and
        (Test-Path -LiteralPath (Join-Path $toolsRoot 'tla2tools.jar')) -and
        ($null -ne (Get-Command java -ErrorAction SilentlyContinue))
    if ($hasFormalTools) {
        Invoke-SubScript -Label "9. formal/scripts/verify-formal.ps1 (Z3 + PBT + TLA+)" -ScriptPath (Join-Path $RepoRoot 'formal\scripts\verify-formal.ps1')
        $formalStatus = 'PASS'
    } elseif ($RequireFormal) {
        throw "FAIL: -RequireFormal set but Z3/tla2tools.jar/java not bootstrapped. Run: formal\scripts\bootstrap.ps1"
    } else {
        Write-Step "9. formal/scripts/verify-formal.ps1 (SKIPPED - Z3/TLC not bootstrapped)"
        Write-Host "WARN: formal SMT/TLC gate skipped; run formal\scripts\bootstrap.ps1 to enable full formal gating." -ForegroundColor Yellow
    }

    Write-Host ""
    Write-Host "================ monorepo summary ================"
    Write-Host "tools.env sync (4-way):  PASS"
    Write-Host "root markdown links:     PASS"
    Write-Host "verify_docs + self-test: PASS"
    Write-Host "verify_invariants:       PASS"
    Write-Host "gen_smt AST lock:        PASS"
    Write-Host "CPU/ gate:               PASS"
    Write-Host "GPU/ gate:               PASS"
    Write-Host "Colab/ gate (0 CU):      PASS"
    Write-Host "Cockpit/ gate (0 CU):    PASS"
    Write-Host "FIBC v1 & sci interop:   PASS"
    Write-Host "formal gate (Z3/TLC):    $formalStatus"
    Write-Host "=================================================="
    if ($formalStatus -eq 'PASS') {
        Write-Host "Overall: PASS" -ForegroundColor Green
    } else {
        Write-Host "Overall: PASS (PARTIAL: formal Z3/TLC skipped)" -ForegroundColor Yellow
    }
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    $exitCode = 1
}

exit $exitCode
