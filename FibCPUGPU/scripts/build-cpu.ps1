param(
    [switch]$Test
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RootDir = Split-Path -Parent $ScriptDir
$CpuDir = Join-Path $RootDir "engines\cpu"
$BuildDir = Join-Path $RootDir "build"
$ObjDir = Join-Path $BuildDir "cpu_obj_win"
$TestBinDir = Join-Path $BuildDir "cpu_tests_win"

if (-not (Test-Path $BuildDir)) {
    New-Item -ItemType Directory -Path $BuildDir -Force | Out-Null
}
if (-not (Test-Path $ObjDir)) {
    New-Item -ItemType Directory -Path $ObjDir -Force | Out-Null
}

$gppCmd = Get-Command g++.exe -ErrorAction SilentlyContinue
if (-not $gppCmd) {
    $candidates = @(
        "C:\mingw64\bin\g++.exe",
        "C:\msys64\mingw64\bin\g++.exe",
        "C:\msys64\ucrt64\bin\g++.exe"
    )
    foreach ($c in $candidates) {
        if (Test-Path $c) {
            $gppCmd = Get-Command $c
            break
        }
    }
}
if (-not $gppCmd) {
    Write-Error "MinGW-w64 g++.exe not found in PATH or standard directories."
    exit 1
}

$CXX = $gppCmd.Source
$CommonFlags = @(
    "-std=c++20",
    "-O3",
    "-march=haswell",
    "-mavx2",
    "-mbmi2",
    "-madx",
    "-pthread",
    "-Wall",
    "-Wextra",
    "-Werror",
    "-I", (Join-Path $RootDir "engines\common"),
    "-I", (Join-Path $CpuDir "src")
)
$StaticLinkFlags = @(
    "-static",
    "-static-libgcc",
    "-static-libstdc++",
    "-Wl,-Bstatic",
    "-lpthread"
)

$SrcNames = @("main.cpp", "takahashi_cpu.cpp", "range_l1tiled.cpp")
$StrideSrc = Join-Path $CpuDir "src\stride_qdelta.cpp"
if (Test-Path $StrideSrc) {
    $SrcNames += "stride_qdelta.cpp"
}
$StreamSrc = Join-Path $CpuDir "src\stream_cpu.cpp"
if (Test-Path $StreamSrc) {
    $SrcNames += "stream_cpu.cpp"
}
$C2Src = Join-Path $CpuDir "src\calc_c2_ntt.cpp"
if (Test-Path $C2Src) {
    $SrcNames += "calc_c2_ntt.cpp"
}

$ObjFiles = @()
foreach ($s in $SrcNames) {
    $srcPath = Join-Path (Join-Path $CpuDir "src") $s
    $objName = [System.IO.Path]::ChangeExtension($s, ".o")
    $objPath = Join-Path $ObjDir $objName
    & $CXX @CommonFlags -c $srcPath -o $objPath
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
    $ObjFiles += $objPath
}

$OutExe = Join-Path $BuildDir "fibcpugpu-cpu.exe"
& $CXX @CommonFlags @ObjFiles -o $OutExe @StaticLinkFlags
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

$objdumpCmd = Get-Command objdump.exe -ErrorAction SilentlyContinue
if (-not $objdumpCmd) {
    $mingwBinDir = Split-Path -Parent $CXX
    $candObjdump = Join-Path $mingwBinDir "objdump.exe"
    if (Test-Path $candObjdump) {
        $objdumpCmd = Get-Command $candObjdump
    }
}
if (-not $objdumpCmd) {
    Write-Error "objdump.exe not found in PATH or MinGW directory; cannot verify 0 AVX-512 zmm invariant."
    exit 1
}
$zmmMatches = & $objdumpCmd.Source -d $OutExe | Select-String -Pattern "\bzmm"
if ($zmmMatches) {
    Write-Error "AVX-512 zmm instruction found in $OutExe"
    exit 1
}

Write-Host "PASS: built static Windows worker $OutExe (0 zmm verified via objdump)"

if ($Test) {
    if (-not (Test-Path $TestBinDir)) {
        New-Item -ItemType Directory -Path $TestBinDir -Force | Out-Null
    }
    $libObjs = $ObjFiles | Where-Object { -not $_.EndsWith("main.o") }

    $testArith = Join-Path $TestBinDir "test_common_arith.exe"
    & $CXX @CommonFlags (Join-Path $CpuDir "tests\test_common_arith.cpp") -o $testArith @StaticLinkFlags
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & $testArith
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    $testL1 = Join-Path $TestBinDir "test_l1tiled_range.exe"
    & $CXX @CommonFlags (Join-Path $CpuDir "tests\test_l1tiled_range.cpp") @libObjs -o $testL1 @StaticLinkFlags
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & $testL1
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    $testProto = Join-Path $TestBinDir "test_protocol_cpu.exe"
    & $CXX @CommonFlags (Join-Path $CpuDir "tests\test_protocol_cpu.cpp") @libObjs -o $testProto @StaticLinkFlags
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & $testProto
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "PASS: 3/3 native Windows C++ non-GMP tests green (6 GMP-backed suites run in WSL2 via scripts/check-wsl.sh)"
}
