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

    # 7. Lucas (LUCC v1) and pair bi-frame byte-for-byte SHA-256 parity (fibcalc == fibtitan)
    Write-Step "7. Lucas (LUCC v1) and pair bi-frame byte-for-byte SHA-256 parity (fibcalc == fibtitan)"
    $lucasIndices = @(0, 1, 2, 10, 92, 93, 1000, 10000, 100000)
    foreach ($n in $lucasIndices) {
        $cpuLucc = Join-Path $TmpDir ("cpu_l_{0}.lucc" -f $n)
        $gpuLucc = Join-Path $TmpDir ("gpu_l_{0}.lucc" -f $n)

        $global:LASTEXITCODE = 0
        & $FibcalcBin -n "$n" -algo fast -sequence lucas -format bin -o $cpuLucc | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcalc -n $n -sequence lucas -format bin exited $LASTEXITCODE"
        }

        $global:LASTEXITCODE = 0
        $gpuLCalcRaw = & $FibtitanBin calc "$n" --engine inproc --sequence lucas --format bin -o $gpuLucc --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibtitan calc $n --sequence lucas failed (exit $LASTEXITCODE)"
        }
        $gpuLRep = ($gpuLCalcRaw -join "`n") | ConvertFrom-Json

        $cpuLHash = Get-FileSha256Lower $cpuLucc
        $gpuLHash = Get-FileSha256Lower $gpuLucc
        $cpuLLen = (Get-Item -LiteralPath $cpuLucc).Length
        $gpuLLen = (Get-Item -LiteralPath $gpuLucc).Length
        if ($cpuLHash -cne $gpuLHash -or $cpuLLen -ne $gpuLLen -or $gpuLHash -cne [string]$gpuLRep.lucc_sha256) {
            throw "FAIL: LUCC byte mismatch for L($n): cpu=($cpuLLen B, $cpuLHash) vs gpu=($gpuLLen B, $gpuLHash, json=$($gpuLRep.lucc_sha256))"
        }

        $global:LASTEXITCODE = 0
        $verLRaw = & $FibtitanBin verify $cpuLucc --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibtitan verify cpu LUCC failed for L($n) (exit $LASTEXITCODE)"
        }
        $verLRep = ($verLRaw -join "`n") | ConvertFrom-Json
        if ($verLRep.status -ne 'VERIFIED_END_TO_END' -or -not $verLRep.verified -or $verLRep.target_kind -ne 'lucc' -or $verLRep.sequence -ne 'lucas' -or -not $verLRep.lucas_identity_ok) {
            throw "FAIL: unexpected fibtitan verify LUCC report for L($n): status=$($verLRep.status) kind=$($verLRep.target_kind)"
        }

        $global:LASTEXITCODE = 0
        $cpuVerL = (& $FibcalcBin -verify $gpuLucc) -join "`n"
        if ($LASTEXITCODE -ne 0 -or -not $cpuVerL.Contains('VERIFIED_END_TO_END')) {
            throw "FAIL: fibcalc -verify gpu LUCC failed for L($n) (exit $LASTEXITCODE)"
        }

        $cpuPair = Join-Path $TmpDir ("cpu_p_{0}.pair" -f $n)
        $gpuPair = Join-Path $TmpDir ("gpu_p_{0}.pair" -f $n)

        $global:LASTEXITCODE = 0
        & $FibcalcBin -n "$n" -algo fast -sequence pair -format bin -o $cpuPair | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibcalc -n $n -sequence pair -format bin exited $LASTEXITCODE"
        }

        $global:LASTEXITCODE = 0
        & $FibtitanBin calc "$n" --engine inproc --sequence pair --format bin -o $gpuPair --json | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibtitan calc $n --sequence pair failed (exit $LASTEXITCODE)"
        }

        $cpuPHash = Get-FileSha256Lower $cpuPair
        $gpuPHash = Get-FileSha256Lower $gpuPair
        $cpuPLen = (Get-Item -LiteralPath $cpuPair).Length
        $gpuPLen = (Get-Item -LiteralPath $gpuPair).Length
        if ($cpuPHash -cne $gpuPHash -or $cpuPLen -ne $gpuPLen) {
            throw "FAIL: pair bi-frame byte mismatch for N=${n}: cpu=($cpuPLen B, $cpuPHash) vs gpu=($gpuPLen B, $gpuPHash)"
        }

        $global:LASTEXITCODE = 0
        $verPRaw = & $FibtitanBin verify $cpuPair --json
        if ($LASTEXITCODE -ne 0) {
            throw "FAIL: fibtitan verify cpu pair failed for N=$n (exit $LASTEXITCODE)"
        }
        $verPRep = ($verPRaw -join "`n") | ConvertFrom-Json
        if ($verPRep.status -ne 'VERIFIED_END_TO_END' -or -not $verPRep.verified -or $verPRep.target_kind -ne 'pair' -or [int]$verPRep.items -ne 2 -or -not $verPRep.lucas_identity_ok) {
            throw "FAIL: unexpected fibtitan verify pair report for N=${n}: status=$($verPRep.status) kind=$($verPRep.target_kind) items=$($verPRep.items)"
        }

        $global:LASTEXITCODE = 0
        $cpuVerP = (& $FibcalcBin -verify $gpuPair) -join "`n"
        if ($LASTEXITCODE -ne 0 -or -not $cpuVerP.Contains('VERIFIED_END_TO_END')) {
            throw "FAIL: fibcalc -verify gpu pair failed for N=$n (exit $LASTEXITCODE)"
        }
        Write-Host ("  N={0}: LUCC ({1} B, {2}) & pair ({3} B) exact match" -f $n, $cpuLLen, $cpuLHash, $cpuPLen)
    }
    Write-Host "OK: LUCC v1 and pair bi-frame parity verified ($($lucasIndices.Count)/$($lucasIndices.Count) indices)" -ForegroundColor Green

    # 8. Cross-engine TitanCert v1.2 attestation (lucas & pair, Pell, Binet 832b, Merkle 16M, Ed25519, CompareCerts)
    Write-Step "8. Cross-engine TitanCert v1.2 attestation (lucas & pair, Pell, Binet 832b, Merkle 16M, Ed25519, CompareCerts)"
    $utf8NoBom = [System.Text.UTF8Encoding]::new($false)
    $edPrivPath = Join-Path $TmpDir "interop_ed25519.priv"
    $edPubPath = Join-Path $TmpDir "interop_ed25519.pub"
    [System.IO.File]::WriteAllText($edPrivPath, "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20`n", $utf8NoBom)

    $cpuLucasBin = Join-Path $TmpDir "crypto_cpu_l10000.lucc"
    $cpuLucasCert = Join-Path $TmpDir "crypto_cpu_l10000.cert.json"
    $gpuLucasBin = Join-Path $TmpDir "crypto_gpu_l10000.lucc"
    $gpuLucasCert = Join-Path $TmpDir "crypto_gpu_l10000.cert.json"

    $global:LASTEXITCODE = 0
    & $FibcalcBin -n "10000" -algo fast -sequence lucas -format bin -o $cpuLucasBin -cert-out $cpuLucasCert -merkle-chunk "16M" -sign-key $edPrivPath | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibcalc v1.2 lucas cert exited $LASTEXITCODE"
    }
    $global:LASTEXITCODE = 0
    & $FibtitanBin calc "10000" --engine inproc --sequence lucas --format bin -o $gpuLucasBin --cert-out $gpuLucasCert --merkle-chunk "16M" --sign-key $edPrivPath --json | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan v1.2 lucas cert exited $LASTEXITCODE"
    }

    $cpuLCertObj = (Get-Content -LiteralPath $cpuLucasCert -Raw) | ConvertFrom-Json
    $gpuLCertObj = (Get-Content -LiteralPath $gpuLucasCert -Raw) | ConvertFrom-Json
    $lucasMerkle = [string]$cpuLCertObj.lucas_merkle_root_sha256
    $edPubHex = [string]$cpuLCertObj.ed25519_pubkey

    if ($cpuLCertObj.cert_version -ne 'titancert-v1.2' -or $gpuLCertObj.cert_version -ne 'titancert-v1.2' -or $cpuLCertObj.sequence -ne 'lucas' -or $gpuLCertObj.sequence -ne 'lucas' -or -not $cpuLCertObj.lucas_identity_ok -or -not $gpuLCertObj.lucas_identity_ok) {
        throw "FAIL: invalid TitanCert v1.2 lucas metadata"
    }
    if ([string]$cpuLCertObj.lucc_sha256 -cne [string]$gpuLCertObj.lucc_sha256 -or [string]$cpuLCertObj.lucas_boundary_sha256 -cne [string]$gpuLCertObj.lucas_boundary_sha256 -or $lucasMerkle.Length -ne 64 -or $lucasMerkle -cne [string]$gpuLCertObj.lucas_merkle_root_sha256 -or $edPubHex.Length -ne 64 -or $edPubHex -cne [string]$gpuLCertObj.ed25519_pubkey) {
        throw "FAIL: TitanCert v1.2 lucas digest/merkle/pubkey mismatch between CPU and GPU"
    }
    [System.IO.File]::WriteAllText($edPubPath, ($edPubHex + "`n"), $utf8NoBom)

    $global:LASTEXITCODE = 0
    $gpuVerCpuLCertRaw = & $FibtitanBin verify $cpuLucasCert --verify-pubkey $edPubPath --require-ed25519 --json
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan verify cpu v1.2 lucas cert exited $LASTEXITCODE"
    }
    $gpuVerCpuLCert = ($gpuVerCpuLCertRaw -join "`n") | ConvertFrom-Json
    if ($gpuVerCpuLCert.status -ne 'CERT_CONSISTENT_NOT_E2E_PROOF' -or -not $gpuVerCpuLCert.verified -or -not $gpuVerCpuLCert.ed25519_verified -or -not $gpuVerCpuLCert.lucas_identity_ok) {
        throw "FAIL: fibtitan verify cpu v1.2 lucas cert invalid report"
    }

    $global:LASTEXITCODE = 0
    $cpuVerGpuLCert = (& $FibcalcBin -verify $gpuLucasCert -verify-pubkey $edPubPath -require-ed25519) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cpuVerGpuLCert.Contains('CERT_CONSISTENT_NOT_E2E_PROOF') -or -not $cpuVerGpuLCert.Contains('ed25519_verified=true')) {
        throw "FAIL: fibcalc -verify gpu v1.2 lucas cert failed (exit $LASTEXITCODE)"
    }

    $global:LASTEXITCODE = 0
    $cmpLucasOut = (& $FibcalcBin -verify $cpuLucasCert -compare-cert $gpuLucasCert -verify-pubkey $edPubPath -require-ed25519) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cmpLucasOut.Contains('CERT_COMPARE: MATCH')) {
        throw "FAIL: fibcalc -compare-cert v1.2 lucas failed (exit $LASTEXITCODE)"
    }

    $global:LASTEXITCODE = 0
    $gpuVerCpuLuccM = ((& $FibtitanBin verify $cpuLucasBin --merkle-chunk "16M" --merkle-root $lucasMerkle --json) -join "`n") | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $gpuVerCpuLuccM.status -ne 'VERIFIED_END_TO_END' -or -not $gpuVerCpuLuccM.merkle_verified) {
        throw "FAIL: fibtitan verify cpu .lucc with merkle root failed"
    }

    $global:LASTEXITCODE = 0
    $cpuVerGpuLuccM = (& $FibcalcBin -verify $gpuLucasBin -merkle-chunk "16M" -merkle-root $lucasMerkle) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cpuVerGpuLuccM.Contains('VERIFIED_END_TO_END')) {
        throw "FAIL: fibcalc -verify gpu .lucc with merkle root failed"
    }
    Write-Host "  TitanCert v1.2 lucas (Ed25519 + Merkle 16M + CompareCerts): MATCH"

    $cpuPairBin = Join-Path $TmpDir "crypto_cpu_p10000.pair"
    $cpuPairCert = Join-Path $TmpDir "crypto_cpu_p10000.cert.json"
    $gpuPairBin = Join-Path $TmpDir "crypto_gpu_p10000.pair"
    $gpuPairCert = Join-Path $TmpDir "crypto_gpu_p10000.cert.json"

    $global:LASTEXITCODE = 0
    & $FibcalcBin -n "10000" -algo fast -sequence pair -format bin -o $cpuPairBin -cert-out $cpuPairCert -merkle-chunk "16M" -sign-key $edPrivPath | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibcalc v1.2 pair cert exited $LASTEXITCODE"
    }
    $global:LASTEXITCODE = 0
    & $FibtitanBin calc "10000" --engine inproc --sequence pair --format bin -o $gpuPairBin --cert-out $gpuPairCert --merkle-chunk "16M" --sign-key $edPrivPath --json | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "FAIL: fibtitan v1.2 pair cert exited $LASTEXITCODE"
    }

    $cpuPCertObj = (Get-Content -LiteralPath $cpuPairCert -Raw) | ConvertFrom-Json
    $gpuPCertObj = (Get-Content -LiteralPath $gpuPairCert -Raw) | ConvertFrom-Json
    if ($cpuPCertObj.cert_version -ne 'titancert-v1.2' -or $cpuPCertObj.sequence -ne 'pair' -or -not $cpuPCertObj.lucas_identity_ok) {
        throw "FAIL: invalid CPU TitanCert v1.2 pair metadata"
    }
    if ([string]$cpuPCertObj.fibc_sha256 -cne [string]$gpuPCertObj.fibc_sha256 -or [string]$cpuPCertObj.lucc_sha256 -cne [string]$gpuPCertObj.lucc_sha256 -or [string]$cpuPCertObj.merkle_root_sha256 -cne [string]$gpuPCertObj.merkle_root_sha256 -or [string]$cpuPCertObj.lucas_merkle_root_sha256 -cne [string]$gpuPCertObj.lucas_merkle_root_sha256) {
        throw "FAIL: TitanCert v1.2 pair hash/merkle mismatch between CPU and GPU"
    }

    $global:LASTEXITCODE = 0
    $gpuVerCpuPCert = ((& $FibtitanBin verify $cpuPairCert --verify-pubkey $edPubPath --require-ed25519 --json) -join "`n") | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $gpuVerCpuPCert.status -ne 'CERT_CONSISTENT_NOT_E2E_PROOF' -or -not $gpuVerCpuPCert.verified -or -not $gpuVerCpuPCert.ed25519_verified -or -not $gpuVerCpuPCert.lucas_identity_ok) {
        throw "FAIL: fibtitan verify cpu v1.2 pair cert failed"
    }

    $global:LASTEXITCODE = 0
    $cpuVerGpuPCert = (& $FibcalcBin -verify $gpuPairCert -verify-pubkey $edPubPath -require-ed25519) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cpuVerGpuPCert.Contains('CERT_CONSISTENT_NOT_E2E_PROOF') -or -not $cpuVerGpuPCert.Contains('ed25519_verified=true')) {
        throw "FAIL: fibcalc -verify gpu v1.2 pair cert failed"
    }

    $global:LASTEXITCODE = 0
    $cmpPairOut = (& $FibcalcBin -verify $cpuPairCert -compare-cert $gpuPairCert -verify-pubkey $edPubPath -require-ed25519) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cmpPairOut.Contains('CERT_COMPARE: MATCH')) {
        throw "FAIL: fibcalc -compare-cert v1.2 pair failed"
    }

    $global:LASTEXITCODE = 0
    $cpuVerGpuPairCmp = (& $FibcalcBin -verify $gpuPairBin -merkle-chunk "16M" -compare-cert $gpuPairCert) -join "`n"
    if ($LASTEXITCODE -ne 0 -or -not $cpuVerGpuPairCmp.Contains('VERIFIED_END_TO_END') -or -not $cpuVerGpuPairCmp.Contains('CERT_COMPARE: MATCH')) {
        throw "FAIL: fibcalc -verify gpu pair bi-frame -compare-cert failed"
    }
    Write-Host "  TitanCert v1.2 pair (Ed25519 + Merkle 16M + CompareCerts + bi-frame): MATCH"
    Write-Host "OK: cross-engine TitanCert v1.2 (lucas & pair) verified" -ForegroundColor Green

    # 9. PROTO-04 negative witnesses for LUCC v1 & TitanCert v1.2 (exit code 3)
    Write-Step "9. PROTO-04 negative witnesses for LUCC v1 & TitanCert v1.2 (exit code 3)"

    # 9a. Altered L(N) limb -> exit 3 on both engines
    $tamperedLucc = Join-Path $TmpDir "tampered_l10000.lucc"
    $luccBytes = [System.IO.File]::ReadAllBytes($cpuLucasBin)
    $luccBytes[$luccBytes.Length - 1] = [byte]($luccBytes[$luccBytes.Length - 1] -bxor 1)
    [System.IO.File]::WriteAllBytes($tamperedLucc, $luccBytes)

    $prevEAP = $ErrorActionPreference
    $rcGpuTamper = 0
    $rcCpuTamper = 0
    try {
        $ErrorActionPreference = 'Continue'
        $global:LASTEXITCODE = 0
        & $FibtitanBin verify $tamperedLucc --json *> $null
        $rcGpuTamper = $LASTEXITCODE
        $global:LASTEXITCODE = 0
        & $FibcalcBin -verify $tamperedLucc *> $null
        $rcCpuTamper = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prevEAP
    }
    if ($rcGpuTamper -ne 3 -or $rcCpuTamper -ne 3) {
        throw "FAIL: tampered .lucc expected exit 3 on both engines, got gpu=$rcGpuTamper cpu=$rcCpuTamper"
    }
    Write-Host "  negative witness 1 (altered L(10000) limb): rejected with exit 3 (CPU & GPU)"

    # 9b. FIBC/LUCC magic confusion -> exit 3 on both engines
    $confusedAsFibc = Join-Path $TmpDir "lucc_as_fibc.bin"
    $confusedAsLucc = Join-Path $TmpDir "fibc_as_lucc.bin"
    $cfBytes = [System.IO.File]::ReadAllBytes($cpuLucasBin)
    $fibcMagic = [System.Text.Encoding]::ASCII.GetBytes('FIBC')
    [Array]::Copy($fibcMagic, 0, $cfBytes, 0, 4)
    [System.IO.File]::WriteAllBytes($confusedAsFibc, $cfBytes)

    $clBytes = [System.IO.File]::ReadAllBytes($cpuCryptoFibc)
    $luccMagic = [System.Text.Encoding]::ASCII.GetBytes('LUCC')
    [Array]::Copy($luccMagic, 0, $clBytes, 0, 4)
    [System.IO.File]::WriteAllBytes($confusedAsLucc, $clBytes)

    $prevEAP = $ErrorActionPreference
    $rcGpuCf = 0; $rcCpuCf = 0; $rcGpuCl = 0; $rcCpuCl = 0
    try {
        $ErrorActionPreference = 'Continue'
        $global:LASTEXITCODE = 0
        & $FibtitanBin verify $confusedAsFibc --json *> $null
        $rcGpuCf = $LASTEXITCODE
        $global:LASTEXITCODE = 0
        & $FibcalcBin -verify $confusedAsFibc *> $null
        $rcCpuCf = $LASTEXITCODE
        $global:LASTEXITCODE = 0
        & $FibtitanBin verify $confusedAsLucc --json *> $null
        $rcGpuCl = $LASTEXITCODE
        $global:LASTEXITCODE = 0
        & $FibcalcBin -verify $confusedAsLucc *> $null
        $rcCpuCl = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prevEAP
    }
    if ($rcGpuCf -ne 3 -or $rcCpuCf -ne 3 -or $rcGpuCl -ne 3 -or $rcCpuCl -ne 3) {
        throw "FAIL: FIBC/LUCC magic confusion expected exit 3, got gpu_cf=$rcGpuCf cpu_cf=$rcCpuCf gpu_cl=$rcGpuCl cpu_cl=$rcCpuCl"
    }
    Write-Host "  negative witness 2 (FIBC/LUCC magic confusion): rejected with exit 3 (CPU & GPU)"

    # 9c. Cross-sequence CompareCerts (fib vs lucas at same N=10000) -> exit 3
    $prevEAP = $ErrorActionPreference
    $rcCrossSeq = 0
    try {
        $ErrorActionPreference = 'Continue'
        $global:LASTEXITCODE = 0
        & $FibcalcBin -verify $cpuCryptoCert -compare-cert $gpuLucasCert *> $null
        $rcCrossSeq = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prevEAP
    }
    if ($rcCrossSeq -ne 3) {
        throw "FAIL: CompareCerts fib vs lucas expected exit 3, got $rcCrossSeq"
    }
    Write-Host "  negative witness 3 (CompareCerts fib vs lucas): rejected with exit 3"
    Write-Host "OK: all 3 PROTO-04 Lucas/v1.2 negative witnesses verified" -ForegroundColor Green

    Write-Host ""
    Write-Host "================ interop summary ================"
    Write-Host "single-frame FIBC v1:    PASS ($($singleIndices.Count) indices)"
    Write-Host "multi-frame FIBC v1:     PASS (6 items)"
    Write-Host "reverse SHA-256 parity:  PASS ($($reverseIndices.Count) indices)"
    Write-Host "scientific parity:       PASS ($sciChecked cases)"
    Write-Host "crypto attestation v1.1: PASS (TitanCert + Merkle + CompareCerts + exit-3 guard)"
    Write-Host "LUCC v1 & pair parity:   PASS ($($lucasIndices.Count) indices)"
    Write-Host "crypto attestation v1.2: PASS (lucas & pair + Pell + Merkle + Ed25519 + CompareCerts)"
    Write-Host "PROTO-04 Lucas guards:   PASS (3/3 exit-3 negative witnesses)"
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
