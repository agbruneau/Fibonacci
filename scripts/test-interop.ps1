#!/usr/bin/env pwsh
# test-interop.ps1 - Cross-engine FIBC v1 and scientific notation interoperability suite
# between CPU/ (fibcalc) and GPU/ (fibtitan) on Windows PowerShell 5.1 and pwsh.
#
# Builds temporary binaries into a temp directory and cleans up everything in finally
# so zero build artifacts are left inside the repository.

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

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

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Get-FileSha256Lower {
    param([string]$Path)
    return (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
}

Initialize-GoToolchain

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("fib-interop-" + [System.Guid]::NewGuid().ToString("N"))
$exitCode = 0

try {
    New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

    $isWin = [System.Environment]::OSVersion.Platform -eq 'Win32NT'
    $ext = if ($isWin) { '.exe' } else { '' }
    $FibcalcBin = Join-Path $TmpDir ("fibcalc" + $ext)
    $FibtitanBin = Join-Path $TmpDir ("fibtitan" + $ext)

    Write-Step "1. Build temporary fibcalc and fibtitan binaries"
    $global:LASTEXITCODE = 0
    go -C (Join-Path $RepoRoot 'CPU') build -trimpath -o $FibcalcBin ./cmd/fibcalc
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: go build fibcalc exited $LASTEXITCODE"
    }
    $global:LASTEXITCODE = 0
    go -C (Join-Path $RepoRoot 'GPU') build -trimpath -o $FibtitanBin ./cmd/fibtitan
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: go build fibtitan exited $LASTEXITCODE"
    }
    Write-Host "OK: built temporary binaries in $TmpDir" -ForegroundColor Green

    # 2. Forward single-frame FIBC v1: fibcalc -> fibtitan verify --json
    Write-Step "2. Forward single-frame FIBC v1 (fibcalc -> fibtitan verify --json)"
    $singleIndices = @(0, 1, 2, 10, 93, 94, 1000, 10000, 100000)
    foreach ($n in $singleIndices) {
        $fibcFile = Join-Path $TmpDir ("cpu_single_{0}.fibc" -f $n)
        $global:LASTEXITCODE = 0
        & $FibcalcBin -n "$n" -algo fast -format bin -o $fibcFile | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcalc -n $n -format bin exited $LASTEXITCODE"
        }
        if (-not (Test-Path -LiteralPath $fibcFile)) {
            throw "FAIL: fibcalc did not create $fibcFile"
        }

        $global:LASTEXITCODE = 0
        $verifyRaw = & $FibtitanBin verify $fibcFile --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibtitan verify failed for F($n) (exit $LASTEXITCODE)"
        }
        $rep = ($verifyRaw -join "`n") | ConvertFrom-Json
        if ($rep.status -ne 'VERIFIED_END_TO_END' -or -not $rep.verified -or $rep.target_kind -ne 'fibc' -or [int]$rep.items -ne 1 -or [uint64]$rep.n -ne [uint64]$n) {
            throw "FAIL: unexpected verify report for F($n): status=$($rep.status) verified=$($rep.verified) kind=$($rep.target_kind) items=$($rep.items) n=$($rep.n)"
        }
        Write-Host ("  F({0}): {1} (sha256={2})" -f $n, $rep.status, $rep.fibc_sha256)
    }
    Write-Host "OK: all $($singleIndices.Count) single-frame FIBC v1 files verified end-to-end" -ForegroundColor Green

    # 3. Multi-frame FIBC v1: fibcalc -list -> fibtitan verify --json
    Write-Step "3. Multi-frame FIBC v1 (fibcalc -list -> fibtitan verify --json)"
    $listFile = Join-Path $TmpDir "cpu_list.fibc"
    $global:LASTEXITCODE = 0
    & $FibcalcBin -list "0,1,2,10,93,94" -algo fast -format bin -o $listFile | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibcalc -list 0,1,2,10,93,94 -format bin exited $LASTEXITCODE"
    }
    $global:LASTEXITCODE = 0
    $listVerifyRaw = & $FibtitanBin verify $listFile --json
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan verify failed on multi-frame FIBC v1 (exit $LASTEXITCODE)"
    }
    $listRep = ($listVerifyRaw -join "`n") | ConvertFrom-Json
    if ($listRep.status -ne 'VERIFIED_END_TO_END' -or -not $listRep.verified -or $listRep.target_kind -ne 'fibc' -or [int]$listRep.items -ne 6 -or [uint64]$listRep.n -ne 94) {
        throw "FAIL: unexpected multi-frame verify report: status=$($listRep.status) verified=$($listRep.verified) items=$($listRep.items) n=$($listRep.n)"
    }
    Write-Host ("  multi-frame (6 items, last N={0}): {1}" -f $listRep.n, $listRep.status)
    Write-Host "OK: multi-frame FIBC v1 stream verified end-to-end" -ForegroundColor Green

    # 4. Reverse direction byte-for-byte SHA-256 identity: fibtitan calc vs fibcalc
    Write-Step "4. Reverse direction byte-for-byte SHA-256 identity (fibtitan calc == fibcalc)"
    $reverseIndices = @(0, 1, 2, 10, 93, 94, 10000)
    foreach ($n in $reverseIndices) {
        $cpuFile = Join-Path $TmpDir ("cpu_rev_{0}.fibc" -f $n)
        $gpuFile = Join-Path $TmpDir ("gpu_rev_{0}.fibc" -f $n)

        $global:LASTEXITCODE = 0
        & $FibcalcBin -n "$n" -algo fast -format bin -o $cpuFile | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcalc -n $n failed (exit $LASTEXITCODE)"
        }

        $global:LASTEXITCODE = 0
        $gpuCalcRaw = & $FibtitanBin calc "$n" --engine inproc --format bin -o $gpuFile --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibtitan calc $n --engine inproc -o failed (exit $LASTEXITCODE)"
        }
        $gpuRep = ($gpuCalcRaw -join "`n") | ConvertFrom-Json

        $cpuHash = Get-FileSha256Lower $cpuFile
        $gpuHash = Get-FileSha256Lower $gpuFile
        $cpuLen = (Get-Item -LiteralPath $cpuFile).Length
        $gpuLen = (Get-Item -LiteralPath $gpuFile).Length

        if ($cpuHash -ne $gpuHash -or $cpuLen -ne $gpuLen -or $gpuHash -ne $gpuRep.fibc_sha256) {
            throw "FAIL: byte mismatch for F($n): cpu=($cpuLen B, $cpuHash) vs gpu=($gpuLen B, $gpuHash, json=$($gpuRep.fibc_sha256))"
        }
        Write-Host ("  F({0}): {1} bytes, sha256={2} (exact match)" -f $n, $cpuLen, $cpuHash)
    }
    Write-Host "OK: reverse direction FIBC v1 byte-for-byte identical" -ForegroundColor Green

    # 5. Exact scientific notation parity across precisions P = 1, 7, 15, 34
    Write-Step "5. Scientific notation exact parity (P = 1, 7, 15, 34)"
    $sciIndices = @(0, 1, 10, 93, 94, 10000)
    $precisions = @(1, 7, 15, 34)
    $sciChecked = 0
    foreach ($n in $sciIndices) {
        foreach ($p in $precisions) {
            $global:LASTEXITCODE = 0
            $cpuOut = & $FibcalcBin -n "$n" -algo fast -format sci -precision "$p"
            if ($LASTEXITCODE -ne 0) {
                throw "FAIL: fibcalc sci failed for F($n) P=$p (exit $LASTEXITCODE)"
            }
            $cpuSci = ($cpuOut -join "`n").Trim()

            $global:LASTEXITCODE = 0
            $gpuOut = & $FibtitanBin calc "$n" --engine inproc --format sci --precision "$p" --json
            if ($LASTEXITCODE -ne 0) {
                throw "FAIL: fibtitan sci failed for F($n) P=$p (exit $LASTEXITCODE)"
            }
            $gpuRep = ($gpuOut -join "`n") | ConvertFrom-Json
            $gpuSci = $gpuRep.sci

            if ($cpuSci -cne $gpuSci) {
                throw "FAIL: scientific notation mismatch for F($n) P=${p}: fibcalc='$cpuSci' vs fibtitan='$gpuSci'"
            }
            $sciChecked++
        }
    }
    Write-Host "OK: exact scientific notation parity verified ($sciChecked/$sciChecked cases)" -ForegroundColor Green

    # 6. Cross-engine cryptographic attestation (TitanCert v1.1 + Merkle RFC 6962 + CompareCerts)
    Write-Step "6. Cross-engine crypto attestation (TitanCert + Merkle RFC 6962 + CompareCerts)"
    $cpuCryptoFibc = Join-Path $TmpDir "crypto_cpu_10000.fibc"
    $cpuCryptoCert = Join-Path $TmpDir "crypto_cpu_10000.cert.json"
    $gpuCryptoFibc = Join-Path $TmpDir "crypto_gpu_10000.fibc"
    $gpuCryptoCert = Join-Path $TmpDir "crypto_gpu_10000.cert.json"
    $gpuOtherCert = Join-Path $TmpDir "crypto_gpu_94.cert.json"

    $global:LASTEXITCODE = 0
    & $FibcalcBin -n "10000" -algo fast -format bin -o $cpuCryptoFibc -cert-out $cpuCryptoCert -merkle-chunk "16M" | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibcalc -n 10000 -cert-out -merkle-chunk 16M exited $LASTEXITCODE"
    }

    $global:LASTEXITCODE = 0
    & $FibtitanBin calc "10000" --engine inproc --format bin -o $gpuCryptoFibc --cert-out $gpuCryptoCert --merkle-chunk "16M" --json | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan calc 10000 --cert-out --merkle-chunk 16M exited $LASTEXITCODE"
    }

    $global:LASTEXITCODE = 0
    & $FibtitanBin calc "94" --engine inproc --cert-out $gpuOtherCert --merkle-chunk "16M" --json | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan calc 94 --cert-out exited $LASTEXITCODE"
    }

    $cpuCertObj = (Get-Content -LiteralPath $cpuCryptoCert -Raw) | ConvertFrom-Json
    $gpuCertObj = (Get-Content -LiteralPath $gpuCryptoCert -Raw) | ConvertFrom-Json
    $merkleRoot = [string]$cpuCertObj.merkle_root_sha256
    if ([string]::IsNullOrWhiteSpace($merkleRoot) -or $merkleRoot.Length -ne 64 -or $merkleRoot -cne [string]$gpuCertObj.merkle_root_sha256) {
        throw "FAIL: merkle_root_sha256 mismatch: cpu='$merkleRoot' vs gpu='$($gpuCertObj.merkle_root_sha256)'"
    }
    if ([string]$cpuCertObj.fibc_sha256 -cne [string]$gpuCertObj.fibc_sha256 -or [string]$cpuCertObj.boundary_sha256 -cne [string]$gpuCertObj.boundary_sha256) {
        throw "FAIL: cert hash mismatch between CPU and GPU TitanCert"
    }

    # 6a. fibtitan verify CPU cert -> CERT_CONSISTENT_NOT_E2E_PROOF
    $global:LASTEXITCODE = 0
    $gpuVerCpuCertRaw = & $FibtitanBin verify $cpuCryptoCert --json
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan verify cpu cert exited $LASTEXITCODE"
    }
    $gpuVerCpuCert = ($gpuVerCpuCertRaw -join "`n") | ConvertFrom-Json
    if ($gpuVerCpuCert.status -ne 'CERT_CONSISTENT_NOT_E2E_PROOF' -or -not $gpuVerCpuCert.verified) {
        throw "FAIL: unexpected fibtitan verify cpu cert status: $($gpuVerCpuCert.status) verified=$($gpuVerCpuCert.verified)"
    }
    Write-Host "  fibtitan verify cpu.cert.json: $($gpuVerCpuCert.status)"

    # 6b. fibcalc -verify GPU cert -> CERT_CONSISTENT_NOT_E2E_PROOF
    $global:LASTEXITCODE = 0
    $cpuVerGpuCert = (& $FibcalcBin -verify $gpuCryptoCert) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cpuVerGpuCert.Contains('CERT_CONSISTENT_NOT_E2E_PROOF')) {
        throw "FAIL: fibcalc -verify gpu cert failed (exit $LASTEXITCODE): $cpuVerGpuCert"
    }
    Write-Host "  fibcalc -verify gpu.cert.json: CERT_CONSISTENT_NOT_E2E_PROOF"

    # 6c. fibcalc -verify CPU cert -compare-cert GPU cert -> CERT_COMPARE: MATCH
    $global:LASTEXITCODE = 0
    $cmpOut = (& $FibcalcBin -verify $cpuCryptoCert -compare-cert $gpuCryptoCert) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cmpOut.Contains('CERT_COMPARE: MATCH')) {
        throw "FAIL: fibcalc -compare-cert failed (exit $LASTEXITCODE): $cmpOut"
    }
    Write-Host "  fibcalc -compare-cert (CPU vs GPU): CERT_COMPARE: MATCH"

    # 6d. fibtitan verify CPU .fibc with Merkle root -> VERIFIED_END_TO_END
    $global:LASTEXITCODE = 0
    $gpuVerCpuFibcRaw = & $FibtitanBin verify $cpuCryptoFibc --merkle-chunk "16M" --merkle-root $merkleRoot --json
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan verify cpu .fibc with merkle root exited $LASTEXITCODE"
    }
    $gpuVerCpuFibc = ($gpuVerCpuFibcRaw -join "`n") | ConvertFrom-Json
    if ($gpuVerCpuFibc.status -ne 'VERIFIED_END_TO_END' -or -not $gpuVerCpuFibc.verified -or -not $gpuVerCpuFibc.merkle_verified) {
        throw "FAIL: unexpected fibtitan merkle verify report: status=$($gpuVerCpuFibc.status) merkle_verified=$($gpuVerCpuFibc.merkle_verified)"
    }
    Write-Host "  fibtitan verify cpu.fibc (Merkle): $($gpuVerCpuFibc.status)"

    # 6e. fibcalc -verify GPU .fibc with Merkle root -> VERIFIED_END_TO_END
    $global:LASTEXITCODE = 0
    $cpuVerGpuFibc = (& $FibcalcBin -verify $gpuCryptoFibc -merkle-chunk "16M" -merkle-root $merkleRoot) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cpuVerGpuFibc.Contains('VERIFIED_END_TO_END')) {
        throw "FAIL: fibcalc -verify gpu .fibc with merkle root failed (exit $LASTEXITCODE): $cpuVerGpuFibc"
    }
    Write-Host "  fibcalc -verify gpu.fibc (Merkle): VERIFIED_END_TO_END"

    # 6f. Negative witness: F(10000) cert vs F(94) cert must fail with exit code 3
    $prevEAP = $ErrorActionPreference
    $negRc = 0
    try {
        $ErrorActionPreference = 'Continue'
        $global:LASTEXITCODE = 0
        & $FibcalcBin -verify $cpuCryptoCert -compare-cert $gpuOtherCert *> $null
        $negRc = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prevEAP
    }
    if ($negRc -ne 3) {
        throw "FAIL: negative compare-cert (F(10000) vs F(94)) expected exit 3, got $negRc"
    }
    Write-Host "  negative witness (F(10000) vs F(94)): rejected with exit 3"
    Write-Host "OK: cross-engine TitanCert, Merkle RFC 6962, CompareCerts, and negative guard verified" -ForegroundColor Green

    Write-Host ""
    Write-Host "================ interop summary ================"
    Write-Host "single-frame FIBC v1:    PASS ($($singleIndices.Count) indices)"
    Write-Host "multi-frame FIBC v1:     PASS (6 items)"
    Write-Host "reverse SHA-256 parity:  PASS ($($reverseIndices.Count) indices)"
    Write-Host "scientific parity:       PASS ($sciChecked cases)"
    Write-Host "crypto attestation:      PASS (TitanCert + Merkle + CompareCerts + exit-3 guard)"
    Write-Host "================================================="
    Write-Host "Overall: PASS" -ForegroundColor Green
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    $exitCode = 1
} finally {
    if (Test-Path -LiteralPath $TmpDir) {
        Remove-Item -LiteralPath $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

exit $exitCode
