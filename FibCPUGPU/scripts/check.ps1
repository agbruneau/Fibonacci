#!/usr/bin/env pwsh
# check.ps1 - Local pre-commit quality gate for FibCPUGPU (PowerShell 5.1 and pwsh).

[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

$CoverageFloor = 90.0
$FibcCoverageFloor = 95.0
$ExpectedModule = 'github.com/agbruneau/Fibonacci/FibCPUGPU'

# Step 0: Load pinned tool versions from scripts/tools.env.
$ToolsEnv = @{}
foreach ($line in Get-Content (Join-Path $PSScriptRoot 'tools.env')) {
    if ($line -match '^\s*([A-Z_][A-Z0-9_]*)=(.+?)\s*$') {
        $ToolsEnv[$Matches[1]] = $Matches[2]
    }
}
foreach ($required in @('GOLANGCI_LINT', 'GOVULNCHECK')) {
    if (-not $ToolsEnv.ContainsKey($required)) {
        Write-Host "FAIL: $required missing from scripts/tools.env" -ForegroundColor Red
        exit 1
    }
}

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Invoke-HardStep {
    param(
        [string]$Name,
        [scriptblock]$Action
    )
    Write-Step $Name
    $global:LASTEXITCODE = 0
    & $Action
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: $Name (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }
    Write-Host "OK: $Name" -ForegroundColor Green
}

function Get-GitOutputOrDefault {
    param(
        [string[]]$GitArgs,
        [string]$Fallback
    )
    $prevEAP = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    $global:LASTEXITCODE = 0
    $out = & git @GitArgs 2>$null
    $rc = $LASTEXITCODE
    $ErrorActionPreference = $prevEAP
    if ($rc -eq 0 -and $null -ne $out) {
        $val = ($out | Select-Object -First 1).ToString().Trim()
        if (-not [string]::IsNullOrWhiteSpace($val)) {
            return $val
        }
    }
    return $Fallback
}

# Step 0b: Ensure Go >= 1.27.5 so GO-2026-7038 (encoding/json@go1.27.4) is resolved cleanly.
$global:LASTEXITCODE = 0
$curGoVer = ((& go env GOVERSION 2>$null) | Out-String).Trim()
if ($LASTEXITCODE -eq 0 -and $curGoVer -match '^go1\.(?:26\.|27\.[0-4](?:\.|$))') {
    $env:GOTOOLCHAIN = 'go1.27.5'
}

# Step 1a: Build and verify zero third-party Go dependencies.
Invoke-HardStep -Name "1a. go build ./..." -Action { go build ./... }

Write-Step "1a. go list -m all (zero third-party deps)"
$global:LASTEXITCODE = 0
$mods = @(go list -m all)
if ($LASTEXITCODE -ne 0) {
    Write-Host "FAIL: go list -m all exited $LASTEXITCODE" -ForegroundColor Red
    exit 1
}
if ($mods.Count -ne 1 -or $mods[0].Trim() -ne $ExpectedModule) {
    Write-Host "FAIL: unexpected module dependencies in go list -m all:" -ForegroundColor Red
    $mods | ForEach-Object { Write-Host $_ -ForegroundColor Red }
    exit 1
}
Write-Host "OK: single module ($ExpectedModule)" -ForegroundColor Green

# Step 1b: Build real CLI binary with BUILD_FLAGS and export FIBCPUGPU_BIN before running tests.
$isWin = [System.Environment]::OSVersion.Platform -eq 'Win32NT'
$binRel = if ($isWin) { 'build\fibcpugpu.exe' } else { 'build/fibcpugpu' }
if (-not (Test-Path 'build')) {
    New-Item -ItemType Directory -Force -Path 'build' | Out-Null
}
$Version = Get-GitOutputOrDefault -GitArgs @('describe', '--tags', '--always', '--dirty') -Fallback 'dev'
$Commit = Get-GitOutputOrDefault -GitArgs @('rev-parse', '--short', 'HEAD') -Fallback 'unknown'
$LdFlagsArg = "-ldflags=-s -w -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Version=$Version -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Commit=$Commit"
Invoke-HardStep -Name "1b. compile $binRel" -Action { go build $LdFlagsArg -trimpath -o $binRel ./cmd/fibcpugpu }
$env:FIBCPUGPU_BIN = (Resolve-Path $binRel).Path
Write-Host "FIBCPUGPU_BIN=$($env:FIBCPUGPU_BIN)"

# Step 2: Static vet
Invoke-HardStep -Name "2. go vet ./..." -Action { go vet ./... }

# Step 3: Tests and coverage (require CGO + C compiler for -race unless explicitly overridden).
$global:LASTEXITCODE = 0
$cgoEnabled = (go env CGO_ENABLED) -eq '1'
$cc = Get-Command gcc -ErrorAction SilentlyContinue
if ($null -eq $cc) { $cc = Get-Command clang -ErrorAction SilentlyContinue }
$raceArgs = @()
$raceSummary = 'SKIPPED'
if ($cgoEnabled -and $null -ne $cc) {
    $raceArgs = @('-race')
    $raceSummary = 'ENABLED'
    Write-Host "race detector: ENABLED (CGO_ENABLED=1, $($cc.Name) on PATH)" -ForegroundColor Green
} elseif ($env:FIBCPUGPU_ALLOW_NO_RACE -eq '1') {
    Write-Host "race detector: SKIPPED (FIBCPUGPU_ALLOW_NO_RACE=1 override)" -ForegroundColor Yellow
} else {
    Write-Host "FAIL: race detector unavailable (requires CGO_ENABLED=1 and gcc or clang on PATH; set FIBCPUGPU_ALLOW_NO_RACE=1 only for non-gate diagnostics)" -ForegroundColor Red
    exit 1
}
Invoke-HardStep -Name "3. go test $raceArgs -shuffle=on -count=1 -timeout 30m -coverprofile coverage.out ./..." -Action {
    go test @raceArgs '-p=1' '-shuffle=on' '-count=1' '-timeout' '30m' -coverprofile coverage.out ./...
}

# Step 4: Architecture layering, repository invariants, golden vectors, and binary smoke check.
Invoke-HardStep -Name "4. go test -count=1 ./internal (arch and invariants)" -Action {
    go test '-count=1' ./internal -run '^(TestArchitectureLayering|TestRepoInvariants)$'
}

Write-Step "4. verify 6 golden FIBC v1 vectors (cli verify --no-fibcpu)"
$vecs = @(Get-ChildItem (Join-Path 'contracts' 'fib_*.fibc'))
if ($vecs.Count -ne 6) {
    Write-Host "FAIL: expected 6 golden vectors in contracts/fib_*.fibc, found $($vecs.Count)" -ForegroundColor Red
    exit 1
}
foreach ($v in $vecs) {
    $global:LASTEXITCODE = 0
    & $env:FIBCPUGPU_BIN verify --no-fibcpu -q $v.FullName
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: verify failed on golden vector $($v.Name) (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }
}
Write-Host "OK: 6 golden FIBC v1 vectors verified via compiled binary" -ForegroundColor Green

Write-Step "4. compiled binary --version smoke check"
$global:LASTEXITCODE = 0
$verOut = & $env:FIBCPUGPU_BIN --version
if ($LASTEXITCODE -ne 0) {
    Write-Host "FAIL: fibcpugpu --version exited $LASTEXITCODE" -ForegroundColor Red
    exit 1
}
$verText = ($verOut -join "`n").Trim()
if ([string]::IsNullOrWhiteSpace($verText)) {
    Write-Host "FAIL: fibcpugpu --version produced empty output" -ForegroundColor Red
    exit 1
}
Write-Host "OK: compiled binary --version ($verText)" -ForegroundColor Green

# Step 5: Linter
Write-Step "5. golangci-lint run ./... ($($ToolsEnv['GOLANGCI_LINT']))"
$global:LASTEXITCODE = 0
go run $ToolsEnv['GOLANGCI_LINT'] run ./...
if ($LASTEXITCODE -ne 0) {
    Write-Host "FAIL: golangci-lint exited $LASTEXITCODE." -ForegroundColor Red
    if ($LASTEXITCODE -ne 1) {
        Write-Host "      Exit != 1 indicates a linter runtime or configuration error rather than findings." -ForegroundColor Red
        Write-Host "      Check GOLANGCI_LINT in scripts/tools.env and .golangci.yml." -ForegroundColor Red
    }
    exit 1
}
Write-Host "OK: golangci-lint" -ForegroundColor Green

# Step 6: Coverage floor (>= 90.0%) parsed with InvariantCulture.
Write-Step "6. coverage floor (>= $CoverageFloor%)"
$global:LASTEXITCODE = 0
$coverFunc = go tool cover -func coverage.out
if ($LASTEXITCODE -ne 0) {
    Write-Host "FAIL: go tool cover -func exit $LASTEXITCODE" -ForegroundColor Red
    exit 1
}
$totalLine = $coverFunc | Select-String -Pattern '^total:' | Select-Object -First 1
if ($null -eq $totalLine) {
    Write-Host "FAIL: could not locate 'total:' line in coverage output." -ForegroundColor Red
    exit 1
}
$match = [regex]::Match($totalLine.ToString(), '([0-9]+(?:\.[0-9]+)?)%')
if (-not $match.Success) {
    Write-Host "FAIL: could not parse coverage percentage from: $($totalLine.ToString())" -ForegroundColor Red
    exit 1
}
$total = [double]::Parse($match.Groups[1].Value, [System.Globalization.CultureInfo]::InvariantCulture)
Write-Host ("Total coverage: {0}%" -f $match.Groups[1].Value)
if ($total -lt $CoverageFloor) {
    Write-Host ("FAIL: coverage {0}% < {1}%" -f $match.Groups[1].Value, $CoverageFloor) -ForegroundColor Red
    exit 1
}
Write-Host ("OK: coverage {0}% >= {1}%" -f $match.Groups[1].Value, $CoverageFloor) -ForegroundColor Green

# Step 6b: Pure leaf internal/fibc coverage floor (>= 95.0%).
Write-Step "6b. internal/fibc coverage floor (>= $FibcCoverageFloor%)"
$fibcCoverPath = Join-Path ([System.IO.Path]::GetTempPath()) ("fibcpugpu-fibc-" + [System.Guid]::NewGuid().ToString("N") + ".out")
try {
    $allLines = @(Get-Content 'coverage.out')
    if ($allLines.Count -lt 2) {
        Write-Host "FAIL: coverage.out is empty." -ForegroundColor Red
        exit 1
    }
    $fibcPrefix = "$ExpectedModule/internal/fibc/"
    $fibcLines = New-Object System.Collections.Generic.List[string]
    $fibcLines.Add($allLines[0])
    for ($i = 1; $i -lt $allLines.Count; $i++) {
        if ($allLines[$i].StartsWith($fibcPrefix, [System.StringComparison]::Ordinal)) {
            $fibcLines.Add($allLines[$i])
        }
    }
    if ($fibcLines.Count -lt 2) {
        Write-Host "FAIL: no internal/fibc coverage blocks found in coverage.out." -ForegroundColor Red
        exit 1
    }
    [System.IO.File]::WriteAllLines($fibcCoverPath, $fibcLines, [System.Text.UTF8Encoding]::new($false))
    $global:LASTEXITCODE = 0
    $fibcCoverFunc = go tool cover -func $fibcCoverPath
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: go tool cover -func (internal/fibc) exit $LASTEXITCODE" -ForegroundColor Red
        exit 1
    }
    $fibcTotalLine = $fibcCoverFunc | Select-String -Pattern '^total:' | Select-Object -First 1
    if ($null -eq $fibcTotalLine) {
        Write-Host "FAIL: could not locate 'total:' line in internal/fibc coverage output." -ForegroundColor Red
        exit 1
    }
    $fibcMatch = [regex]::Match($fibcTotalLine.ToString(), '([0-9]+(?:\.[0-9]+)?)%')
    if (-not $fibcMatch.Success) {
        Write-Host "FAIL: could not parse internal/fibc coverage percentage from: $($fibcTotalLine.ToString())" -ForegroundColor Red
        exit 1
    }
    $fibcTotal = [double]::Parse($fibcMatch.Groups[1].Value, [System.Globalization.CultureInfo]::InvariantCulture)
    Write-Host ("internal/fibc coverage: {0}%" -f $fibcMatch.Groups[1].Value)
    if ($fibcTotal -lt $FibcCoverageFloor) {
        Write-Host ("FAIL: internal/fibc coverage {0}% < {1}%" -f $fibcMatch.Groups[1].Value, $FibcCoverageFloor) -ForegroundColor Red
        exit 1
    }
    Write-Host ("OK: internal/fibc coverage {0}% >= {1}%" -f $fibcMatch.Groups[1].Value, $FibcCoverageFloor) -ForegroundColor Green
} finally {
    if (Test-Path $fibcCoverPath) {
        Remove-Item -Force $fibcCoverPath
    }
}

# Step 7: Vulnerability scan
Write-Step "7. govulncheck ./... ($($ToolsEnv['GOVULNCHECK']))"
$hadSslCert = -not [string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable('SSL_CERT_FILE'))
$prevGodebug = [Environment]::GetEnvironmentVariable('GODEBUG')
$vulnExit = 1
try {
    if ($hadSslCert) {
        if ([string]::IsNullOrWhiteSpace($prevGodebug)) {
            $env:GODEBUG = 'x509sslcertoverrideplatform=1'
        } else {
            $env:GODEBUG = "x509sslcertoverrideplatform=1,$prevGodebug"
        }
    }
    $global:LASTEXITCODE = 0
    go run $ToolsEnv['GOVULNCHECK'] ./...
    $vulnExit = $LASTEXITCODE
} finally {
    if ($hadSslCert) {
        [Environment]::SetEnvironmentVariable('GODEBUG', $prevGodebug)
    }
}
if ($vulnExit -ne 0) {
    Write-Host "FAIL: govulncheck reported reachable vulnerabilities or could not run." -ForegroundColor Red
    exit 1
}
Write-Host "OK: govulncheck" -ForegroundColor Green

Write-Host ""
Write-Host "================ summary ================"
Write-Host "race detector:           $raceSummary"
Write-Host "build/vet/test/coverage: PASS"
Write-Host "arch/invariants:         PASS"
Write-Host "lint:                    PASS"
Write-Host "govulncheck:             PASS"
Write-Host "========================================"
Write-Host "Overall: PASS" -ForegroundColor Green
exit 0
