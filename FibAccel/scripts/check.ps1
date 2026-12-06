#!/usr/bin/env pwsh
# check.ps1 - Local pre-commit quality gate for FibAccel (PowerShell 5.1 and pwsh).

[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

$CoverageFloor = 90.0
$ExpectedModule = 'github.com/agbruneau/Fibonacci/FibAccel'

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

# Step 1b: Build real CLI binary and export FIBACCEL_BIN before running tests.
$isWin = [System.Environment]::OSVersion.Platform -eq 'Win32NT'
$binRel = if ($isWin) { 'build\fibaccel.exe' } else { 'build/fibaccel' }
if (-not (Test-Path 'build')) {
    New-Item -ItemType Directory -Force -Path 'build' | Out-Null
}
Invoke-HardStep -Name "1b. compile $binRel" -Action { go build -trimpath -o $binRel ./cmd/fibaccel }
$env:FIBACCEL_BIN = (Resolve-Path $binRel).Path
Write-Host "FIBACCEL_BIN=$($env:FIBACCEL_BIN)"

# Step 2: Static vet
Invoke-HardStep -Name "2. go vet ./..." -Action { go vet ./... }

# Step 3: Tests and coverage (auto-detect CGO + C compiler for -race).
$global:LASTEXITCODE = 0
$cgoEnabled = (go env CGO_ENABLED) -eq '1'
$cc = Get-Command gcc -ErrorAction SilentlyContinue
if ($null -eq $cc) { $cc = Get-Command clang -ErrorAction SilentlyContinue }
$raceArgs = @()
if ($cgoEnabled -and $null -ne $cc) {
    $raceArgs = @('-race')
    Write-Host "race detector: ENABLED (CGO_ENABLED=1, $($cc.Name) on PATH)" -ForegroundColor Green
} else {
    Write-Host "race detector: SKIPPED (requires CGO_ENABLED=1 and gcc or clang on PATH)" -ForegroundColor Yellow
}
Invoke-HardStep -Name "3. go test $raceArgs -shuffle=on -count=1 -coverprofile coverage.out ./..." -Action {
    go test @raceArgs '-shuffle=on' '-count=1' -coverprofile coverage.out ./...
}

# Step 4: Architecture layering, repository invariants, golden vectors, and binary smoke check.
Invoke-HardStep -Name "4. go test -count=1 ./internal (arch and invariants)" -Action {
    go test '-count=1' ./internal -run '^(TestArchitectureLayering|TestRepoInvariants)$'
}

Write-Step "4. verify 6 golden FIBC v1 vectors"
$vecs = @(Get-ChildItem (Join-Path 'contracts' 'fib_*.fibc'))
if ($vecs.Count -ne 6) {
    Write-Host "FAIL: expected 6 golden vectors in contracts/fib_*.fibc, found $($vecs.Count)" -ForegroundColor Red
    exit 1
}
foreach ($v in $vecs) {
    $global:LASTEXITCODE = 0
    & $env:FIBACCEL_BIN verify --no-fibgo -q $v.FullName | Out-Null
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: fibaccel verify failed on $($v.Name) (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }
}
Write-Host "OK: 6 golden FIBC v1 vectors verified" -ForegroundColor Green

Write-Step "4. compiled binary --version smoke check"
$global:LASTEXITCODE = 0
$verOut = & $env:FIBACCEL_BIN --version
if ($LASTEXITCODE -ne 0) {
    Write-Host "FAIL: fibaccel --version exited $LASTEXITCODE" -ForegroundColor Red
    exit 1
}
$verText = ($verOut -join "`n").Trim()
if ([string]::IsNullOrWhiteSpace($verText)) {
    Write-Host "FAIL: fibaccel --version produced empty output" -ForegroundColor Red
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

# Step 7: Vulnerability scan
Write-Step "7. govulncheck ./... ($($ToolsEnv['GOVULNCHECK']))"
$global:LASTEXITCODE = 0
go run $ToolsEnv['GOVULNCHECK'] ./...
if ($LASTEXITCODE -ne 0) {
    Write-Host "FAIL: govulncheck reported reachable vulnerabilities or could not run." -ForegroundColor Red
    exit 1
}
Write-Host "OK: govulncheck" -ForegroundColor Green

Write-Host ""
Write-Host "================ summary ================"
Write-Host "build/vet/test/coverage: PASS"
Write-Host "arch/invariants:         PASS"
Write-Host "lint:                    PASS"
Write-Host "govulncheck:             PASS"
Write-Host "========================================"
Write-Host "Overall: PASS" -ForegroundColor Green
exit 0
