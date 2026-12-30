#!/usr/bin/env pwsh
# check.ps1 - Local pre-commit gate for FibCPU (Windows hosts, PS 5.1 strict).
#
# Steps (stop at first hard failure):
#   1. go build ./...
#   1b. Zero AVX-512 zmm instruction check on fibcalc module symbols (amd64)
#       via `go tool objdump -gnu` + double negative witness (PROTO-04 + stdlib)
#   2. go vet ./...
#   3. go test -race -shuffle=on -count=1 -coverprofile <temp> ./...
#   4. golangci-lint run ./...
#   5. go run $GOSEC -tags purego ./...
#   6. coverage floor (>= 90.0% on the module total, invariant culture)
#   7. govulncheck ./...
#
# -CoverageOnly: skip to a no-race test run + the coverage floor.
# -AllowNoRace: opt-out allowing execution without CGO/gcc.

param(
    [switch]$CoverageOnly,
    [switch]$AllowNoRace
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

function Get-GoVersion {
    param([string]$Version)
    if ($Version -match '^go(\d+)\.(\d+)(?:\.(\d+))?') {
        $patch = if ($Matches.ContainsKey(3) -and -not [string]::IsNullOrEmpty($Matches[3])) {
            [int]$Matches[3]
        } else {
            0
        }
        return [version]::new([int]$Matches[1], [int]$Matches[2], $patch)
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
    if (Test-Path $sdkRoot) {
        $candidates += Get-ChildItem -Path $sdkRoot -Filter 'go*' -Directory -ErrorAction SilentlyContinue |
            ForEach-Object { Join-Path $_.FullName 'bin\go.exe' }
    }
    $modRoot = Join-Path $gopathVal 'pkg\mod\golang.org'
    if (Test-Path $modRoot) {
        $candidates += Get-ChildItem -Path $modRoot -Filter 'toolchain@v0.0.1-go*.windows-*' -Directory -ErrorAction SilentlyContinue |
            ForEach-Object { Join-Path $_.FullName 'bin\go.exe' }
    }

    $bestBin = $null
    $bestVer = $null
    foreach ($cand in $candidates) {
        if (-not (Test-Path $cand)) { continue }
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

    Write-Host "FAIL: Go >= 1.26 toolchain not found on PATH or under $modRoot" -ForegroundColor Red
    exit 1
}

Initialize-GoToolchain

# Run from repo root regardless of the caller's cwd.
$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

$CoverageFloor = 90.0
$MinModuleSymbols = 20
$CoverageFile = Join-Path ([System.IO.Path]::GetTempPath()) ("fibcpu-coverage-" + [System.Guid]::NewGuid().ToString("N") + ".out")
$ZmmBinFile = Join-Path ([System.IO.Path]::GetTempPath()) ("fibcalc-zmm-" + [System.Guid]::NewGuid().ToString("N") + ".exe")

# Pinned tool versions -- same file check.sh and the Makefile read.
$ToolsEnv = @{}
foreach ($line in Get-Content (Join-Path $PSScriptRoot 'tools.env')) {
    if ($line -match '^\s*([A-Z_][A-Z0-9_]*)=(.+?)\s*$') {
        $ToolsEnv[$Matches[1]] = $Matches[2]
    }
}
foreach ($required in @('GOLANGCI_LINT', 'GOVULNCHECK', 'GOSEC')) {
    if (-not $ToolsEnv.ContainsKey($required) -or [string]::IsNullOrWhiteSpace($ToolsEnv[$required])) {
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
    & $Action
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: $Name (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }
    Write-Host "OK: $Name" -ForegroundColor Green
}

function Get-ObjdumpZMMStats {
    param([string[]]$Lines)
    $symCount = 0
    $hits = 0
    foreach ($line in $Lines) {
        if ($line -match '^TEXT\s+') {
            $symCount++
            continue
        }
        $inst = $line -replace '^\s*\S+:\d+\s+0x[0-9a-fA-F]+\s+[0-9a-fA-F]+\s+', ''
        if ($inst -cmatch '\b(?:zmm|Z)(?:[0-9]|[12][0-9]|3[01])\b') {
            $hits++
        }
    }
    return [PSCustomObject]@{
        SymCount = $symCount
        ZMMHits  = $hits
    }
}

function Test-ZeroAVX512ZMM {
    Write-Step "zero AVX-512 zmm check on fibcalc (module symbols)"
    $arch = (& go env GOARCH).Trim()
    if ($arch -ne 'amd64') {
        Write-Host "SKIP: zero-zmm check (GOARCH: $arch)" -ForegroundColor Yellow
        return "SKIP (GOARCH: $arch)"
    }

    $synthetic = @(
        'TEXT github.com/agbruneau/Fib/CPU/internal/arith.proto04Witness(SB) C:/synthetic.go',
        '  synthetic.go:1	0x1000	62f1fd4858c1	VADDPD Z1, Z0, Z0 // vaddpd %zmm1,%zmm0,%zmm0',
        '  synthetic.go:2	0x1006	62f1fe486f08	VMOVDQU64 0(AX), Z1 // vmovdqu64 (%rax),%zmm1',
        '  synthetic.go:3	0x100c	4801c3	ADDQ AX, BX // add %rax,%rbx'
    )
    $protoStats = Get-ObjdumpZMMStats -Lines $synthetic
    if ($protoStats.SymCount -ne 1 -or $protoStats.ZMMHits -ne 2) {
        Write-Host "FAIL: PROTO-04 negative witness failed (syms=$($protoStats.SymCount), hits=$($protoStats.ZMMHits))" -ForegroundColor Red
        exit 1
    }

    & go build -o $ZmmBinFile ./cmd/fibcalc
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: go build ./cmd/fibcalc for zero-zmm check (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }

    $witnessOut = & go tool objdump -gnu -s 'AVX512|avx512|ieeeCLMUL' $ZmmBinFile
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: go tool objdump stdlib witness failed (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }
    $witnessStats = Get-ObjdumpZMMStats -Lines @($witnessOut)
    if ($witnessStats.SymCount -lt 1 -or $witnessStats.ZMMHits -lt 1) {
        Write-Host "FAIL: stdlib AVX512 negative witness failed (syms=$($witnessStats.SymCount), hits=$($witnessStats.ZMMHits))" -ForegroundColor Red
        exit 1
    }

    $modOut = & go tool objdump -gnu -s '^(github\.com/agbruneau/Fib/CPU/|main\.)' $ZmmBinFile
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: go tool objdump module scan failed (exit $LASTEXITCODE)" -ForegroundColor Red
        exit 1
    }
    $modStats = Get-ObjdumpZMMStats -Lines @($modOut)
    if ($modStats.SymCount -lt $MinModuleSymbols) {
        Write-Host "FAIL: expected >= $MinModuleSymbols module symbols in fibcalc disassembly, got $($modStats.SymCount)" -ForegroundColor Red
        exit 1
    }
    if ($modStats.ZMMHits -ne 0) {
        Write-Host "FAIL: found $($modStats.ZMMHits) AVX-512 zmm instructions in fibcalc module symbols" -ForegroundColor Red
        exit 1
    }

    $msg = "PASS (0 zmm across $($modStats.SymCount) module symbols, double witness OK)"
    Write-Host "OK: $msg" -ForegroundColor Green
    return $msg
}

function Test-CoverageFloor {
    Write-Step "coverage floor (>= $CoverageFloor%)"
    $coverFunc = go tool cover -func $CoverageFile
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
}

try {
    if ($CoverageOnly) {
        Invoke-HardStep -Name "go test -shuffle=on -count=1 -coverprofile <temp> ./... (coverage-only mode)" -Action { go test -shuffle=on -count=1 -coverprofile $CoverageFile ./... | Out-Null }
        Test-CoverageFloor
        exit 0
    }

    # 1. Build
    Invoke-HardStep -Name "go build ./..." -Action { go build ./... }

    # 1b. Zero AVX-512 zmm check
    $zmmStatus = Test-ZeroAVX512ZMM

    # 2. Vet
    Invoke-HardStep -Name "go vet ./..." -Action { go vet ./... }

    # 3. Tests + coverage
    $cgoEnabled = (go env CGO_ENABLED) -eq '1'
    $cc = Get-Command gcc -ErrorAction SilentlyContinue
    if ($null -eq $cc) { $cc = Get-Command clang -ErrorAction SilentlyContinue }
    $raceArgs = @()
    $raceStatus = "DISABLED"
    if ($cgoEnabled -and $null -ne $cc) {
        $raceArgs = @('-race')
        $raceStatus = "ENABLED ($($cc.Name))"
        Write-Host "race detector: ENABLED (CGO_ENABLED=1, $($cc.Name) on PATH)" -ForegroundColor Green
    } elseif ($AllowNoRace) {
        $raceStatus = "SKIPPED (-AllowNoRace)"
        Write-Host "race detector: SKIPPED (-AllowNoRace specified; needs CGO_ENABLED=1 and gcc/clang)" -ForegroundColor Yellow
    } else {
        Write-Host "FAIL: race detector unavailable (requires CGO_ENABLED=1 and gcc/clang on PATH; pass -AllowNoRace to opt out)." -ForegroundColor Red
        exit 1
    }
    $testLabel = if ($raceArgs.Count -gt 0) {
        "go test $($raceArgs -join ' ') -shuffle=on -count=1 -coverprofile <temp> ./..."
    } else {
        "go test -shuffle=on -count=1 -coverprofile <temp> ./..."
    }
    Invoke-HardStep -Name $testLabel -Action { go test @raceArgs -shuffle=on -count=1 -coverprofile $CoverageFile ./... }

    # 4. Lint
    Write-Step "golangci-lint run ./... ($($ToolsEnv['GOLANGCI_LINT']))"
    go run $ToolsEnv['GOLANGCI_LINT'] run ./...
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: golangci-lint exited $LASTEXITCODE." -ForegroundColor Red
        if ($LASTEXITCODE -ne 1) {
            Write-Host "      Exit != 1 means the linter could not run (config mismatch, or" -ForegroundColor Red
            Write-Host "      the pinned version cannot build). Check GOLANGCI_LINT in scripts/tools.env." -ForegroundColor Red
        }
        exit 1
    }
    Write-Host "OK: golangci-lint" -ForegroundColor Green

    # 5. Security scan (gosec standalone with -tags purego)
    Invoke-HardStep -Name "gosec -tags purego ./... ($($ToolsEnv['GOSEC']))" -Action { go run $ToolsEnv['GOSEC'] -tags purego ./... }

    # 6. Coverage floor (>= 90.0%)
    Test-CoverageFloor

    # 7. Vulnerability scan
    Write-Step "govulncheck ./... ($($ToolsEnv['GOVULNCHECK']))"
    go run $ToolsEnv['GOVULNCHECK'] ./...
    if ($LASTEXITCODE -ne 0) {
        Write-Host "FAIL: govulncheck reported reachable vulnerabilities (or could not run)." -ForegroundColor Red
        exit 1
    }
    Write-Host "OK: govulncheck" -ForegroundColor Green

    # Summary
    Write-Host ""
    Write-Host "================ summary ================"
    Write-Host "race detector:           $raceStatus"
    Write-Host "zero AVX-512 zmm:        $zmmStatus"
    Write-Host "build/vet/test/coverage: PASS"
    Write-Host "lint:                    PASS"
    Write-Host "gosec (-tags purego):    PASS"
    Write-Host "govulncheck:             PASS"
    Write-Host "========================================"
    Write-Host "Overall: PASS" -ForegroundColor Green
    exit 0
} finally {
    if (Test-Path $CoverageFile) {
        Remove-Item -Force $CoverageFile -ErrorAction SilentlyContinue
    }
    if (Test-Path $ZmmBinFile) {
        Remove-Item -Force $ZmmBinFile -ErrorAction SilentlyContinue
    }
}
