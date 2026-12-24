#!/usr/bin/env pwsh
# check.ps1 - Local pre-commit quality gate for FibCockpit (Windows PowerShell 5.1 and pwsh, 0 CU).

param(
    [switch]$GoOnly
)

[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$env:GOTOOLCHAIN = 'local'

$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

$CoverageFloor = 90.0
$DomainCoverageFloor = 95.0
$ArtifactsCoverageFloor = 95.0
$SchedulerCoverageFloor = 95.0
$ExpectedModule = 'github.com/agbruneau/Fib/Cockpit'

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
        throw "FAIL: $Name (exit $LASTEXITCODE)"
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

function Test-PkgCoverageFloor {
    param(
        [string]$PkgSubpath,
        [double]$Floor,
        [string]$TempCoverPath
    )
    Write-Step "6. $PkgSubpath coverage floor (>= $Floor%)"
    $allLines = @(Get-Content 'coverage.out')
    if ($allLines.Count -lt 2) {
        throw "FAIL: coverage.out is empty."
    }
    $pkgPrefix = "$ExpectedModule/$PkgSubpath/"
    $pkgLines = New-Object System.Collections.Generic.List[string]
    $pkgLines.Add($allLines[0])
    for ($i = 1; $i -lt $allLines.Count; $i++) {
        if ($allLines[$i].StartsWith($pkgPrefix, [System.StringComparison]::Ordinal)) {
            $pkgLines.Add($allLines[$i])
        }
    }
    if ($pkgLines.Count -lt 2) {
        throw "FAIL: no $PkgSubpath coverage blocks found in coverage.out."
    }
    [System.IO.File]::WriteAllLines($TempCoverPath, $pkgLines, [System.Text.UTF8Encoding]::new($false))
    $global:LASTEXITCODE = 0
    $pkgCoverFunc = go tool cover -func $TempCoverPath
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: go tool cover -func ($PkgSubpath) exit $LASTEXITCODE"
    }
    $pkgTotalLine = $pkgCoverFunc | Select-String -Pattern '^total:' | Select-Object -First 1
    if ($null -eq $pkgTotalLine) {
        throw "FAIL: could not locate 'total:' line in $PkgSubpath coverage output."
    }
    $pkgMatch = [regex]::Match($pkgTotalLine.ToString(), '([0-9]+(?:\.[0-9]+)?)%')
    if (-not $pkgMatch.Success) {
        throw "FAIL: could not parse $PkgSubpath coverage percentage from: $($pkgTotalLine.ToString())"
    }
    $pkgTotal = [double]::Parse($pkgMatch.Groups[1].Value, [System.Globalization.CultureInfo]::InvariantCulture)
    Write-Host ("{0} coverage: {1}%" -f $PkgSubpath, $pkgMatch.Groups[1].Value)
    if ($pkgTotal -lt $Floor) {
        throw ("FAIL: {0} coverage {1}% < {2}%" -f $PkgSubpath, $pkgMatch.Groups[1].Value, $Floor)
    }
    Write-Host ("OK: {0} coverage {1}% >= {2}%" -f $PkgSubpath, $pkgMatch.Groups[1].Value, $Floor) -ForegroundColor Green
}

$tmpRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("fibcockpit-gate-" + [System.Guid]::NewGuid().ToString("N"))
$domainCoverPath = Join-Path $tmpRoot "domain.out"
$artifactsCoverPath = Join-Path $tmpRoot "artifacts.out"
$schedulerCoverPath = Join-Path $tmpRoot "scheduler.out"
$exitCode = 0
$raceSummary = 'SKIPPED'
$webSummary = 'SKIPPED (-GoOnly)'

try {
    New-Item -ItemType Directory -Force -Path $tmpRoot | Out-Null

    # Step 0: Load pinned tool versions from scripts/tools.env.
    $ToolsEnv = @{}
    foreach ($line in Get-Content (Join-Path $PSScriptRoot 'tools.env')) {
        if ($line -match '^\s*([A-Z_][A-Z0-9_]*)=(.+?)\s*$') {
            $ToolsEnv[$Matches[1]] = $Matches[2]
        }
    }
    foreach ($required in @('GOLANGCI_LINT', 'GOVULNCHECK')) {
        if (-not $ToolsEnv.ContainsKey($required)) {
            throw "FAIL: $required missing from scripts/tools.env"
        }
    }

    # Step 1a: Build and verify zero third-party Go dependencies.
    Invoke-HardStep -Name "1a. go build ./..." -Action { go build ./... }

    Write-Step "1a. go list -m all and zero go.sum"
    $global:LASTEXITCODE = 0
    $mods = @(go list -m all)
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: go list -m all exited $LASTEXITCODE"
    }
    if ($mods.Count -ne 1 -or $mods[0].Trim() -ne $ExpectedModule) {
        throw "FAIL: unexpected module dependencies in go list -m all: $($mods -join ', ')"
    }
    if (Test-Path 'go.sum') {
        throw "FAIL: go.sum must not exist in zero-dependency module"
    }
    Write-Host "OK: single module ($ExpectedModule), zero go.sum" -ForegroundColor Green

    # Step 1b: Build smoke binary in temp dir (0 leftovers in Cockpit/).
    $isWin = [System.Environment]::OSVersion.Platform -eq 'Win32NT'
    $binName = if ($isWin) { 'cockpit.exe' } else { 'cockpit' }
    $binPath = Join-Path $tmpRoot $binName
    $Version = Get-GitOutputOrDefault -GitArgs @('describe', '--tags', '--always', '--dirty') -Fallback '0.1.0'
    $Commit = Get-GitOutputOrDefault -GitArgs @('rev-parse', '--short', 'HEAD') -Fallback 'unknown'
    $LdFlagsArg = "-ldflags=-s -w -X main.version=$Version -X main.commit=$Commit"
    Invoke-HardStep -Name "1b. compile smoke binary ($binName)" -Action { go build $LdFlagsArg -trimpath -o $binPath ./cmd/cockpit }

    # Step 2: Static vet (native + linux)
    Invoke-HardStep -Name "2. go vet ./... (native)" -Action { go vet ./... }
    $prevGOOS = [Environment]::GetEnvironmentVariable('GOOS')
    try {
        $env:GOOS = 'linux'
        Invoke-HardStep -Name "2b. GOOS=linux go vet ./..." -Action { go vet ./... }
    } finally {
        [Environment]::SetEnvironmentVariable('GOOS', $prevGOOS)
    }

    # Step 3: Tests and atomic coverage (0 CU).
    $global:LASTEXITCODE = 0
    $cgoEnabled = (go env CGO_ENABLED) -eq '1'
    $cc = Get-Command gcc -ErrorAction SilentlyContinue
    if ($null -eq $cc) { $cc = Get-Command clang -ErrorAction SilentlyContinue }
    $raceArgs = @()
    $allowNoRace = [Environment]::GetEnvironmentVariable('FIBCOCKPIT_ALLOW_NO_RACE')
    if ($cgoEnabled -and $null -ne $cc) {
        $raceArgs = @('-race')
        $raceSummary = 'ENABLED'
        Write-Host "race detector: ENABLED (CGO_ENABLED=1, $($cc.Name) on PATH)" -ForegroundColor Green
    } elseif ($allowNoRace -eq '1') {
        Write-Host "race detector: SKIPPED (FIBCOCKPIT_ALLOW_NO_RACE=1 override)" -ForegroundColor Yellow
    } else {
        throw "FAIL: race detector unavailable (requires CGO_ENABLED=1 and gcc or clang on PATH)"
    }
    Invoke-HardStep -Name "3. go test $raceArgs -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile coverage.out ./..." -Action {
        go test @raceArgs '-p=1' '-shuffle=on' '-count=1' '-timeout' '30m' '-covermode=atomic' -coverprofile coverage.out ./...
    }

    # Step 4: Architecture layering, invariants, negative guards, and 0-CU binary smoke checks.
    Invoke-HardStep -Name "4. go test -count=1 ./internal (arch, invariants, negative guards)" -Action {
        go test '-count=1' ./internal -run '^(TestArchitectureLayering|TestArchitectureLayeringRejectsViolations|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'
    }

    Write-Step "4. compiled binary 0-CU smoke check (--version and loopback guard)"
    $global:LASTEXITCODE = 0
    $verOut = & $binPath --version
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: cockpit --version exited $LASTEXITCODE"
    }
    $verText = ($verOut -join "`n").Trim()
    if ([string]::IsNullOrWhiteSpace($verText)) {
        throw "FAIL: cockpit --version produced empty output"
    }
    $prevEAP = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    $global:LASTEXITCODE = 0
    & $binPath --addr 0.0.0.0:8787 2>&1 | Out-Null
    $badAddrRc = $LASTEXITCODE
    $ErrorActionPreference = $prevEAP
    if ($badAddrRc -ne 2) {
        throw "FAIL: cockpit --addr 0.0.0.0:8787 expected exit 2, got $badAddrRc"
    }
    Write-Host "OK: compiled binary smoke ($verText, loopback guard exit 2)" -ForegroundColor Green

    # Step 5: Linter
    Write-Step "5. golangci-lint run ./... ($($ToolsEnv['GOLANGCI_LINT']))"
    $global:LASTEXITCODE = 0
    go run $ToolsEnv['GOLANGCI_LINT'] run ./...
    if ($LASTEXITCODE -ne 0) {
        $lintRc = $LASTEXITCODE
        throw "FAIL: golangci-lint exited $lintRc."
    }
    Write-Host "OK: golangci-lint" -ForegroundColor Green

    # Step 6: Coverage floors (strict > 90.0% global, >= 95.0% domain/artifacts/scheduler).
    Write-Step "6. coverage floor (> $CoverageFloor% strict)"
    $global:LASTEXITCODE = 0
    $coverFunc = go tool cover -func coverage.out
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: go tool cover -func exit $LASTEXITCODE"
    }
    $totalLine = $coverFunc | Select-String -Pattern '^total:' | Select-Object -First 1
    if ($null -eq $totalLine) {
        throw "FAIL: could not locate 'total:' line in coverage output."
    }
    $match = [regex]::Match($totalLine.ToString(), '([0-9]+(?:\.[0-9]+)?)%')
    if (-not $match.Success) {
        throw "FAIL: could not parse coverage percentage from: $($totalLine.ToString())"
    }
    $total = [double]::Parse($match.Groups[1].Value, [System.Globalization.CultureInfo]::InvariantCulture)
    Write-Host ("Total coverage: {0}%" -f $match.Groups[1].Value)
    if ($total -le $CoverageFloor) {
        throw ("FAIL: coverage {0}% <= {1}% (strict > required)" -f $match.Groups[1].Value, $CoverageFloor)
    }
    Write-Host ("OK: coverage {0}% > {1}% (strict)" -f $match.Groups[1].Value, $CoverageFloor) -ForegroundColor Green

    Test-PkgCoverageFloor -PkgSubpath 'internal/domain' -Floor $DomainCoverageFloor -TempCoverPath $domainCoverPath
    Test-PkgCoverageFloor -PkgSubpath 'internal/artifacts' -Floor $ArtifactsCoverageFloor -TempCoverPath $artifactsCoverPath
    Test-PkgCoverageFloor -PkgSubpath 'internal/scheduler' -Floor $SchedulerCoverageFloor -TempCoverPath $schedulerCoverPath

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
        throw "FAIL: govulncheck reported reachable vulnerabilities or could not run."
    }
    Write-Host "OK: govulncheck" -ForegroundColor Green

    # Step 8: Frontend, embedded UI binary, and E2E Playwright (unless -GoOnly).
    if (-not $GoOnly) {
        $pnpm = Get-Command pnpm -ErrorAction SilentlyContinue
        if ($null -eq $pnpm) {
            throw "FAIL: pnpm not found on PATH (required for full gate; pass -GoOnly for Go-only gate)."
        }
        if (-not (Test-Path 'web/package.json')) {
            throw "FAIL: web/package.json missing (pass -GoOnly when frontend is not present)."
        }
        Invoke-HardStep -Name "8a. pnpm --dir web typecheck" -Action { pnpm --dir web typecheck }
        Invoke-HardStep -Name "8b. pnpm --dir web lint" -Action { pnpm --dir web lint }
        Invoke-HardStep -Name "8c. pnpm --dir web test:coverage" -Action { pnpm --dir web test:coverage }
        Invoke-HardStep -Name "8d. pnpm --dir web build" -Action { pnpm --dir web build }

        $embedBin = Join-Path $tmpRoot ('embed-' + $binName)
        Invoke-HardStep -Name "8e. go build -tags embed_web" -Action {
            go build -tags embed_web $LdFlagsArg -trimpath -o $embedBin ./cmd/cockpit
        }
        Invoke-HardStep -Name "8f. go test -tags embed_web ./internal/webui" -Action {
            go test -tags embed_web -count=1 ./internal/webui
        }
        if (Test-Path 'web/e2e') {
            $e2eSpecs = @(Get-ChildItem -Path 'web/e2e' -Filter '*.spec.ts' -ErrorAction SilentlyContinue)
            if ($e2eSpecs.Count -gt 0) {
                $env:COCKPIT_E2E_BIN = $embedBin
                try {
                    Invoke-HardStep -Name "8g. pnpm --dir web test:e2e" -Action { pnpm --dir web test:e2e }
                } finally {
                    [Environment]::SetEnvironmentVariable('COCKPIT_E2E_BIN', $null)
                }
            }
        }
        $webSummary = 'PASS (typecheck, lint, coverage, embed_web)'
    }

    Write-Host ""
    Write-Host "================ summary ================"
    Write-Host "race detector:           $raceSummary"
    Write-Host "build/vet/test/coverage: PASS (> $CoverageFloor% global, >= $DomainCoverageFloor% domain/artifacts/scheduler, 0 CU)"
    Write-Host "arch/invariants:         PASS"
    Write-Host "lint:                    PASS"
    Write-Host "govulncheck:             PASS"
    Write-Host "web/embed/e2e:           $webSummary"
    Write-Host "========================================"
    Write-Host "Overall: PASS" -ForegroundColor Green
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    $exitCode = 1
} finally {
    if (Test-Path 'coverage.out') {
        Remove-Item -Force 'coverage.out'
    }
    if (Test-Path $tmpRoot) {
        Remove-Item -Recurse -Force $tmpRoot
    }
}

exit $exitCode
