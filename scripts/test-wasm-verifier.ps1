#!/usr/bin/env pwsh
# test-wasm-verifier.ps1 - Build GPU/cmd/titancert-wasm into GPU/build/verifier/,
# run GOOS=js GOARCH=wasm go vet, typecheck GPU/web/verifier/ via tsc --checkJs,
# and execute offline Playwright E2E tests on Windows PowerShell 5.1 (0 CU / 0 USD).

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
    throw 'Go >= 1.26 is required.'
}

function Get-GzipByteLength {
    param([string]$FilePath)
    $raw = [System.IO.File]::ReadAllBytes($FilePath)
    $ms = New-Object System.IO.MemoryStream
    try {
        $gz = New-Object System.IO.Compression.GZipStream($ms, [System.IO.Compression.CompressionLevel]::Optimal, $true)
        try {
            $gz.Write($raw, 0, $raw.Length)
        } finally {
            $gz.Dispose()
        }
        return $ms.Length
    } finally {
        $ms.Dispose()
    }
}

Initialize-GoToolchain

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("titancert-wasm-gate-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

$OrigGoOS = $env:GOOS
$OrigGoArch = $env:GOARCH
$OrigGoToolchain = $env:GOTOOLCHAIN
$OrigFibtitan = $env:WASM_VERIFIER_FIBTITAN
$OrigFibcalc = $env:WASM_VERIFIER_FIBCALC

try {
    $env:GOTOOLCHAIN = 'local'

    Write-Output '==> 1. GOOS=js GOARCH=wasm go vet and build GPU/build/verifier/'
    Push-Location (Join-Path $RepoRoot 'GPU')
    try {
        $env:GOOS = 'js'
        $env:GOARCH = 'wasm'
        go vet ./cmd/titancert-wasm
        if ($LASTEXITCODE -ne 0) { throw "go vet js/wasm failed with exit $LASTEXITCODE" }

        $OutVerifierDir = Join-Path (Join-Path $RepoRoot 'GPU') 'build\verifier'
        New-Item -ItemType Directory -Force -Path $OutVerifierDir | Out-Null
        $WasmOutPath = Join-Path $OutVerifierDir 'titancert.wasm'

        go build -trimpath -buildvcs=false -ldflags="-s -w" -o $WasmOutPath ./cmd/titancert-wasm
        if ($LASTEXITCODE -ne 0) { throw "go build js/wasm failed with exit $LASTEXITCODE" }

        $GoRoot = (go env GOROOT).Trim()
        $WasmExecLib = Join-Path $GoRoot 'lib\wasm\wasm_exec.js'
        $WasmExecMisc = Join-Path $GoRoot 'misc\wasm\wasm_exec.js'
        if (Test-Path -LiteralPath $WasmExecLib) {
            Copy-Item -LiteralPath $WasmExecLib -Destination (Join-Path $OutVerifierDir 'wasm_exec.js') -Force
        } elseif (Test-Path -LiteralPath $WasmExecMisc) {
            Copy-Item -LiteralPath $WasmExecMisc -Destination (Join-Path $OutVerifierDir 'wasm_exec.js') -Force
        } else {
            throw "wasm_exec.js not found under $GoRoot"
        }

        Copy-Item -Path (Join-Path $RepoRoot 'GPU\web\verifier\*') -Destination $OutVerifierDir -Force
    } finally {
        $env:GOOS = $OrigGoOS
        $env:GOARCH = $OrigGoArch
        Pop-Location
    }

    $WasmFile = Get-Item -LiteralPath (Join-Path $RepoRoot 'GPU\build\verifier\titancert.wasm')
    $RawBytes = $WasmFile.Length
    $GzipBytes = Get-GzipByteLength $WasmFile.FullName
    $inv = [System.Globalization.CultureInfo]::InvariantCulture
    $RawMiB = ($RawBytes / 1048576.0).ToString('F2', $inv)
    $GzipMiB = ($GzipBytes / 1048576.0).ToString('F2', $inv)
    Write-Output "OK: titancert.wasm built (raw=$RawBytes B / $RawMiB MiB, gzip=$GzipBytes B / $GzipMiB MiB)"

    Write-Output '==> 2. Verify zero package.json in GPU/'
    $PkgFiles = @(Get-ChildItem -Path (Join-Path $RepoRoot 'GPU') -Recurse -Filter 'package.json' -ErrorAction SilentlyContinue)
    if ($PkgFiles.Count -gt 0) {
        throw "Forbidden package.json found under GPU/: $($PkgFiles[0].FullName)"
    }
    Write-Output 'OK: 0 package.json in GPU/'

    $E2EDir = Join-Path $RepoRoot 'scripts\wasm-verifier-e2e'
    $TscCmd = Join-Path $E2EDir 'node_modules\.bin\tsc.cmd'
    $PwCmd = Join-Path $E2EDir 'node_modules\.bin\playwright.cmd'
    if (-not (Test-Path -LiteralPath $TscCmd) -or -not (Test-Path -LiteralPath $PwCmd)) {
        $pnpmCmd = Get-Command pnpm -ErrorAction SilentlyContinue
        if ($null -ne $pnpmCmd -and (Test-Path -LiteralPath (Join-Path $E2EDir 'pnpm-lock.yaml'))) {
            Write-Output '==> 2b. Installing standalone scripts/wasm-verifier-e2e devDependencies (decoupled from Cockpit/web)'
            & pnpm --dir $E2EDir install --frozen-lockfile
            if ($LASTEXITCODE -ne 0) { throw "pnpm install in scripts/wasm-verifier-e2e failed with exit $LASTEXITCODE" }
        }
    }
    if (-not (Test-Path -LiteralPath $TscCmd) -or -not (Test-Path -LiteralPath $PwCmd)) {
        $TscCmd = Join-Path $RepoRoot 'Cockpit\web\node_modules\.bin\tsc.cmd'
        $PwCmd = Join-Path $RepoRoot 'Cockpit\web\node_modules\.bin\playwright.cmd'
    }
    if (-not (Test-Path -LiteralPath $TscCmd) -or -not (Test-Path -LiteralPath $PwCmd)) {
        throw 'Missing tsc.cmd or playwright.cmd: run pnpm --dir scripts/wasm-verifier-e2e install --frozen-lockfile'
    }

    Write-Output '==> 3. tsc --noEmit --checkJs on GPU/web/verifier/'
    $TsConfigPath = Join-Path $RepoRoot 'scripts\wasm-verifier-e2e\tsconfig.json'
    & $TscCmd --noEmit -p $TsConfigPath
    if ($LASTEXITCODE -ne 0) { throw "tsc --checkJs failed with exit $LASTEXITCODE" }
    Write-Output 'OK: tsc --checkJs (0 errors)'

    Write-Output '==> 4. Compile temporary host fibcalc and fibtitan for real cert E2E fixtures'
    $FibcalcBin = Join-Path $TmpDir 'fibcalc.exe'
    $FibtitanBin = Join-Path $TmpDir 'fibtitan.exe'
    Push-Location (Join-Path $RepoRoot 'CPU')
    try {
        go build -o $FibcalcBin ./cmd/fibcalc
        if ($LASTEXITCODE -ne 0) { throw "go build fibcalc failed with exit $LASTEXITCODE" }
    } finally {
        Pop-Location
    }
    Push-Location (Join-Path $RepoRoot 'GPU')
    try {
        go build -o $FibtitanBin ./cmd/fibtitan
        if ($LASTEXITCODE -ne 0) { throw "go build fibtitan failed with exit $LASTEXITCODE" }
    } finally {
        Pop-Location
    }
    Write-Output "OK: temporary host binaries compiled in $TmpDir"

    Write-Output '==> 5. Playwright offline E2E suite (0 external requests, 0 console errors)'
    $env:WASM_VERIFIER_FIBTITAN = $FibtitanBin
    $env:WASM_VERIFIER_FIBCALC = $FibcalcBin
    $PwConfig = Join-Path $RepoRoot 'scripts\wasm-verifier-e2e\playwright.config.mjs'
    & $PwCmd test --config $PwConfig
    if ($LASTEXITCODE -ne 0) { throw "Playwright WASM verifier E2E failed with exit $LASTEXITCODE" }

    Write-Output "Overall: PASS (wasm-verifier, raw=$RawBytes B, gzip=$GzipBytes B, 0 CU / 0 USD)"
} finally {
    $env:GOOS = $OrigGoOS
    $env:GOARCH = $OrigGoArch
    $env:GOTOOLCHAIN = $OrigGoToolchain
    $env:WASM_VERIFIER_FIBTITAN = $OrigFibtitan
    $env:WASM_VERIFIER_FIBCALC = $OrigFibcalc
    if (Test-Path -LiteralPath $TmpDir) {
        Remove-Item -LiteralPath $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
