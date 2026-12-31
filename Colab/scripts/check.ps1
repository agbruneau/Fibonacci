#!/usr/bin/env pwsh
# check.ps1 - Local pre-commit quality gate for FibColab (Windows PowerShell 5.1 and pwsh, 0 CU / 0 USD).
#
# -CoverageOnly: run tests with atomic coverage and enforce global + critical package floors only.
# -AllowNoRace:  opt-out allowing execution without CGO/gcc (or set FIBCOLAB_ALLOW_NO_RACE=1).

param(
    [switch]$CoverageOnly,
    [switch]$AllowNoRace
)

[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$env:GOTOOLCHAIN = 'local'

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
        $global:LASTEXITCODE = 0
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
        $global:LASTEXITCODE = 0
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

Initialize-GoToolchain

$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

$CoverageFloor = 90.0
$BudgetCoverageFloor = 95.0
$RemoteProbeCoverageFloor = 95.0
$ReportCoverageFloor = 95.0
$ExpectedModule = 'github.com/agbruneau/Fib/Colab'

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

function Invoke-NegativeSmokeExit2 {
    param(
        [string]$BinPath,
        [string]$Label,
        [string[]]$CliArgs
    )
    $prevEAP = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    $global:LASTEXITCODE = 0
    $null = & $BinPath @CliArgs 2>&1
    $rc = $LASTEXITCODE
    $ErrorActionPreference = $prevEAP
    if ($rc -ne 2) {
        throw "FAIL: negative smoke [$Label] expected exit 2, got $rc"
    }
}

function Invoke-PyCompileCheck {
    param([string]$RelPyPath)
    Write-Step "2c. python py_compile ($RelPyPath)"
    $prevDontWrite = [Environment]::GetEnvironmentVariable('PYTHONDONTWRITEBYTECODE')
    try {
        $env:PYTHONDONTWRITEBYTECODE = '1'
        foreach ($pyName in @('python3', 'python')) {
            $cmd = Get-Command $pyName -ErrorAction SilentlyContinue
            if ($null -eq $cmd) { continue }
            $prevEAP = $ErrorActionPreference
            $ErrorActionPreference = 'Continue'
            $global:LASTEXITCODE = 0
            $null = & $cmd.Source --version 2>$null
            $verRc = $LASTEXITCODE
            $ErrorActionPreference = $prevEAP
            if ($verRc -ne 0) { continue }

            $global:LASTEXITCODE = 0
            & $cmd.Source -m py_compile $RelPyPath
            if ($LASTEXITCODE -ne 0) {
                throw "FAIL: $pyName -m py_compile $RelPyPath exited $LASTEXITCODE"
            }
            Write-Host "OK: $pyName -m py_compile $RelPyPath" -ForegroundColor Green
            return 'PASS'
        }

        $wslCmd = Get-Command wsl.exe -ErrorAction SilentlyContinue
        if ($null -ne $wslCmd) {
            $prevEAP = $ErrorActionPreference
            $ErrorActionPreference = 'Continue'
            $global:LASTEXITCODE = 0
            $null = & $wslCmd.Source -e python3 --version 2>$null
            $wslVerRc = $LASTEXITCODE
            $ErrorActionPreference = $prevEAP
            if ($wslVerRc -eq 0) {
                $posixPath = $RelPyPath -replace '\\', '/'
                $global:LASTEXITCODE = 0
                & $wslCmd.Source -e env PYTHONDONTWRITEBYTECODE=1 python3 -m py_compile $posixPath
                if ($LASTEXITCODE -ne 0) {
                    throw "FAIL: wsl python3 -m py_compile $posixPath exited $LASTEXITCODE"
                }
                Write-Host "OK: wsl python3 -m py_compile $posixPath" -ForegroundColor Green
                return 'PASS'
            }
        }
    } finally {
        [Environment]::SetEnvironmentVariable('PYTHONDONTWRITEBYTECODE', $prevDontWrite)
    }
    Write-Host "SKIP: python3/python/wsl unavailable for py_compile" -ForegroundColor Yellow
    return 'SKIPPED'
}

function Test-PkgCoverageFloor {
    param(
        [string]$CovFile,
        [string]$PkgSubpath,
        [double]$Floor,
        [string]$TempCoverPath
    )
    Write-Step "6. $PkgSubpath coverage floor (>= $Floor%)"
    $allLines = @(Get-Content $CovFile)
    if ($allLines.Count -lt 2) {
        throw "FAIL: coverage profile is empty."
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
        throw "FAIL: no $PkgSubpath coverage blocks found in coverage profile."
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
    return $pkgMatch.Groups[1].Value
}

$tmpRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("fibcolab-gate-" + [System.Guid]::NewGuid().ToString("N"))
$covFile = Join-Path $tmpRoot "coverage.out"
$budgetCoverPath = Join-Path $tmpRoot "budget.out"
$probeCoverPath = Join-Path $tmpRoot "remoteprobe.out"
$reportCoverPath = Join-Path $tmpRoot "report.out"
$exitCode = 0
$raceSummary = 'SKIPPED'
$pyCompileSummary = 'SKIPPED'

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

    if (-not $CoverageOnly) {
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

        # Step 1b: Build real CLI binary in temp dir (0 leftovers in Colab/).
        $isWin = [System.Environment]::OSVersion.Platform -eq 'Win32NT'
        $binName = if ($isWin) { 'fibcolab.exe' } else { 'fibcolab' }
        $binPath = Join-Path $tmpRoot $binName
        $rawVer = Get-GitOutputOrDefault -GitArgs @('describe', '--tags', '--match', 'Colab/v*', '--dirty') -Fallback ''
        if ([string]::IsNullOrWhiteSpace($rawVer)) {
            $Version = '1.0.0'
        } else {
            $Version = ($rawVer -replace '^Colab/v', '') -replace '^Colab/', ''
        }
        $Commit = Get-GitOutputOrDefault -GitArgs @('rev-parse', '--short', 'HEAD') -Fallback 'unknown'
        $LdFlagsArg = "-ldflags=-s -w -X github.com/agbruneau/Fib/Colab/internal/cli.Version=$Version -X github.com/agbruneau/Fib/Colab/internal/cli.Commit=$Commit"
        Invoke-HardStep -Name "1b. compile smoke binary ($binName, version=$Version)" -Action {
            go build $LdFlagsArg -trimpath -o $binPath ./cmd/fibcolab
        }

        # Step 2: Static vet (windows + linux) and embedded Python syntax check.
        Invoke-HardStep -Name "2a. go vet ./... (native)" -Action { go vet ./... }
        $prevGOOS = [Environment]::GetEnvironmentVariable('GOOS')
        try {
            $env:GOOS = 'linux'
            Invoke-HardStep -Name "2b. GOOS=linux go vet ./..." -Action { go vet ./... }
        } finally {
            [Environment]::SetEnvironmentVariable('GOOS', $prevGOOS)
        }
        $pyCompileSummary = Invoke-PyCompileCheck -RelPyPath 'internal\colabcli\embedded\remote_agent.py'
    }

    # Step 3: Full test suite (includes arch_test, invariants_test, and 0-CU E2E) + atomic coverage.
    $global:LASTEXITCODE = 0
    $cgoEnabled = (go env CGO_ENABLED) -eq '1'
    $cc = Get-Command gcc -ErrorAction SilentlyContinue
    if ($null -eq $cc) { $cc = Get-Command clang -ErrorAction SilentlyContinue }
    $raceArgs = @()
    $allowNoRaceEnv = [Environment]::GetEnvironmentVariable('FIBCOLAB_ALLOW_NO_RACE')
    if ($cgoEnabled -and $null -ne $cc -and -not $AllowNoRace) {
        $raceArgs = @('-race')
        $raceSummary = 'ENABLED'
        Write-Host "race detector: ENABLED (CGO_ENABLED=1, $($cc.Name) on PATH)" -ForegroundColor Green
    } elseif ($AllowNoRace -or $allowNoRaceEnv -eq '1') {
        Write-Host "race detector: SKIPPED (explicit no-race override)" -ForegroundColor Yellow
    } else {
        throw "FAIL: race detector unavailable (requires CGO_ENABLED=1 and gcc or clang on PATH)"
    }
    Invoke-HardStep -Name "3. go test $raceArgs -p=1 -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile <temp> ./..." -Action {
        go test @raceArgs '-p=1' '-shuffle=on' '-count=1' '-timeout' '30m' '-covermode=atomic' -coverprofile $covFile ./...
    }

    if (-not $CoverageOnly) {
        # Step 4: Compiled binary 0-CU / 0-USD smoke and negative exit-2 witnesses
        # (arch_test and invariants_test already ran under -race in Step 3).
        Write-Step "4. compiled binary 0-CU / 0-USD smoke and negative exit-2 witnesses"

        $global:LASTEXITCODE = 0
        $verOut = & $binPath version
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcolab version exited $LASTEXITCODE"
        }
        $verText = ($verOut -join "`n").Trim()
        if ([string]::IsNullOrWhiteSpace($verText)) {
            throw "FAIL: fibcolab version produced empty output"
        }

        $global:LASTEXITCODE = 0
        $verJsonOut = & $binPath version --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcolab version --json exited $LASTEXITCODE"
        }
        $verObj = ($verJsonOut -join "`n") | ConvertFrom-Json
        if ($verObj.schema_version -ne 'fibcolab-v1' -or -not $verObj.ok) {
            throw "FAIL: fibcolab version --json missing schema_version=fibcolab-v1 or ok=true"
        }

        $global:LASTEXITCODE = 0
        $helpOut = & $binPath help
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcolab help exited $LASTEXITCODE"
        }
        if ([string]::IsNullOrWhiteSpace(($helpOut -join "`n"))) {
            throw "FAIL: fibcolab help produced empty output"
        }

        $global:LASTEXITCODE = 0
        $planOut = & $binPath plan 10B --gpu-profile L4 --mode cross-verify --sequence pair --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcolab plan 10B pair exited $LASTEXITCODE"
        }
        $planText = ($planOut -join "`n")
        if (-not $planText.Contains('"n": "10000000000"') -or -not $planText.Contains('"schema_version": "fibcolab-v1"') -or -not $planText.Contains('"sequence": "pair"')) {
            throw "FAIL: fibcolab plan 10B JSON missing expected n/schema_version/sequence fields"
        }

        $global:LASTEXITCODE = 0
        $campOut = & $binPath campaign --provider ssh --profile B --steps 1M --dry-run --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcolab campaign --dry-run exited $LASTEXITCODE"
        }
        $campObj = ($campOut -join "`n") | ConvertFrom-Json
        if (-not $campObj.ok -or -not $campObj.dry_run) {
            throw "FAIL: fibcolab campaign --dry-run JSON expected ok=true and dry_run=true"
        }

        Invoke-NegativeSmokeExit2 -BinPath $binPath -Label 'tpu-rejected' -CliArgs @('run', '1M', '--tpu', 'v6e1')
        Invoke-NegativeSmokeExit2 -BinPath $binPath -Label 'run-no-consent' -CliArgs @('run', '1M', '--gpu', 'L4')
        Invoke-NegativeSmokeExit2 -BinPath $binPath -Label 'run-dry-run' -CliArgs @('run', '1M', '--gpu', 'L4', '--dry-run')
        Invoke-NegativeSmokeExit2 -BinPath $binPath -Label 'session-ssh' -CliArgs @('session', 'up', '--provider', 'ssh')

        Write-Host "OK: compiled binary smoke + 4 negative exit-2 witnesses ($verText)" -ForegroundColor Green

        # Step 5: Linter (distinguish exit 1 findings vs tool/config error)
        Write-Step "5. golangci-lint run ./... ($($ToolsEnv['GOLANGCI_LINT']))"
        $global:LASTEXITCODE = 0
        go run $ToolsEnv['GOLANGCI_LINT'] run ./...
        $lintRc = $LASTEXITCODE
        if ($lintRc -eq 1) {
            throw "FAIL: golangci-lint reported lint findings (exit 1)."
        } elseif ($lintRc -ne 0) {
            throw "FAIL: golangci-lint tool/config error (exit $lintRc)."
        }
        Write-Host "OK: golangci-lint" -ForegroundColor Green
    }

    # Step 6: Global coverage floor (strict > 90.0%) parsed with InvariantCulture.
    Write-Step "6. coverage floor (> $CoverageFloor% strict)"
    $global:LASTEXITCODE = 0
    $coverFunc = go tool cover -func $covFile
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
    $totalStr = $match.Groups[1].Value
    $total = [double]::Parse($totalStr, [System.Globalization.CultureInfo]::InvariantCulture)
    Write-Host ("Total coverage: {0}%" -f $totalStr)
    if ($total -le $CoverageFloor) {
        throw ("FAIL: coverage {0}% <= {1}% (strict > required)" -f $totalStr, $CoverageFloor)
    }
    Write-Host ("OK: coverage {0}% > {1}% (strict)" -f $totalStr, $CoverageFloor) -ForegroundColor Green

    # Step 6b/6c/6d: Critical pure leaves internal/budget, internal/remoteprobe, internal/report (>= 95.0%).
    $budgetCov = Test-PkgCoverageFloor -CovFile $covFile -PkgSubpath 'internal/budget' -Floor $BudgetCoverageFloor -TempCoverPath $budgetCoverPath
    $probeCov = Test-PkgCoverageFloor -CovFile $covFile -PkgSubpath 'internal/remoteprobe' -Floor $RemoteProbeCoverageFloor -TempCoverPath $probeCoverPath
    $reportCov = Test-PkgCoverageFloor -CovFile $covFile -PkgSubpath 'internal/report' -Floor $ReportCoverageFloor -TempCoverPath $reportCoverPath

    if (-not $CoverageOnly) {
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
    }

    Write-Host ""
    Write-Host "================ summary ================"
    Write-Host "go toolchain:            $(go env GOVERSION)"
    Write-Host "race detector:           $raceSummary"
    Write-Host "coverage:                $totalStr% (> $CoverageFloor% global; budget $budgetCov%, remoteprobe $probeCov%, report $reportCov% >= 95.0%, 0 CU)"
    if (-not $CoverageOnly) {
        Write-Host "arch/invariants:         PASS (covered in Step 3 under -race)"
        Write-Host "python py_compile:       $pyCompileSummary"
        Write-Host "binary smoke:            PASS (+ 4 negative exit-2 witnesses)"
        Write-Host "lint:                    PASS"
        Write-Host "govulncheck:             PASS"
    }
    Write-Host "========================================"
    Write-Host "Overall: PASS" -ForegroundColor Green
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    $exitCode = 1
} finally {
    if (Test-Path 'coverage.out') {
        Remove-Item -Force 'coverage.out'
    }
    $pycache = Join-Path $RepoRoot 'internal\colabcli\embedded\__pycache__'
    if (Test-Path $pycache) {
        Remove-Item -Recurse -Force $pycache
    }
    if (Test-Path $tmpRoot) {
        Remove-Item -Recurse -Force $tmpRoot
    }
}

exit $exitCode
