# verify-formal.ps1 - Unified formal verification gate (< 60s, 0 CU / 0 USD).
# Targets Windows PowerShell 5.1+ (pure 7-bit ASCII, LF, Set-StrictMode).

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$FormalDir = Split-Path -Parent $ScriptDir
$RepoRoot = Split-Path -Parent $FormalDir

if ([string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
    throw 'LOCALAPPDATA environment variable is not set'
}

$ToolsRoot = Join-Path $env:LOCALAPPDATA 'fib-formal-tools'
$Z3Exe = Join-Path $ToolsRoot 'z3\bin\z3.exe'
$TlaJar = Join-Path $ToolsRoot 'tla2tools.jar'

if (-not (Test-Path -LiteralPath $Z3Exe)) {
    throw "Missing Z3 binary at $Z3Exe. Run: powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1"
}
if (-not (Test-Path -LiteralPath $TlaJar)) {
    throw "Missing tla2tools.jar at $TlaJar. Run: powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1"
}

$JavaCmd = Get-Command java -ErrorAction SilentlyContinue
if ($null -eq $JavaCmd) {
    throw 'java not found on PATH; OpenJDK 21+ is required. Run: powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1'
}

$env:GOTOOLCHAIN = 'local'
$Inv = [System.Globalization.CultureInfo]::InvariantCulture

function Invoke-CapturedProcess {
    param(
        [string]$FileName,
        [string]$Arguments,
        [string]$WorkingDirectory
    )
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $FileName
    $psi.Arguments = $Arguments
    $psi.WorkingDirectory = $WorkingDirectory
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $proc = [System.Diagnostics.Process]::Start($psi)
    $stdout = $proc.StandardOutput.ReadToEnd()
    $stderr = $proc.StandardError.ReadToEnd()
    $proc.WaitForExit()
    return [pscustomobject]@{
        ExitCode = $proc.ExitCode
        StdOut   = $stdout
        StdErr   = $stderr
    }
}

function Format-ElapsedSeconds {
    param([System.Diagnostics.Stopwatch]$Timer)
    return $Timer.Elapsed.TotalSeconds.ToString('F2', $Inv)
}

$TotalTimer = [System.Diagnostics.Stopwatch]::StartNew()

Push-Location $RepoRoot
try {
    Write-Host '==> (1/4) gen_smt AST & constant lock check'
    $Sw = [System.Diagnostics.Stopwatch]::StartNew()
    & go run formal/smt/gen_smt.go --check
    if ($LASTEXITCODE -ne 0) {
        throw "gen_smt.go --check failed (exit $LASTEXITCODE)"
    }

    Write-Host '==> (2/4) Z3 SMT proofs (QF_BV)'
    foreach ($smtName in @('ntt_arith.smt2', 'garner_192.smt2', 'oracle_bitlen.smt2', 'memory_sat.smt2')) {
        $smtPath = Join-Path $FormalDir (Join-Path 'smt' $smtName)
        $res = Invoke-CapturedProcess -FileName $Z3Exe -Arguments ('"' + $smtPath + '"') -WorkingDirectory $RepoRoot
        $lines = @($res.StdOut -split "`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' })
        $badLines = @($lines | Where-Object { $_ -ne 'unsat' })
        if ($res.ExitCode -ne 0 -or -not [string]::IsNullOrWhiteSpace($res.StdErr) -or $lines.Count -eq 0 -or $badLines.Count -gt 0) {
            throw "Z3 failed on ${smtName} (exit=$($res.ExitCode)): stdout=[$($lines -join ', ')] stderr=[$($res.StdErr.Trim())]"
        }
        Write-Host ("  PASS {0} ({1} unsat)" -f $smtName, $lines.Count.ToString($Inv))
    }
    $SmtElapsed = Format-ElapsedSeconds -Timer $Sw
    Write-Host "  SMT phase completed in ${SmtElapsed}s"

    Write-Host '==> (3/4) Property-based, parity & fuzz state machines (CPU rapid/parity + Cockpit testing.F, 0 CU)'
    $Sw = [System.Diagnostics.Stopwatch]::StartNew()
    & go test -C CPU -race -count=1 ./internal/fibc ./internal/fib ./internal/arith -run 'Rapid|Property|TestGCController|TestNTTKernelsParity20|TestArithKernelsParity'
    if ($LASTEXITCODE -ne 0) {
        throw "CPU rapid/property/parity tests failed (exit $LASTEXITCODE)"
    }
    & go test -C Cockpit -race -count=1 ./internal/adapters ./internal/scheduler -run 'FuzzNormalizeExitCode|FuzzSchedulerStateMachine'
    if ($LASTEXITCODE -ne 0) {
        throw "Cockpit fuzz seed tests failed (exit $LASTEXITCODE)"
    }
    & go test -C Cockpit -run '^$' -fuzz '^FuzzNormalizeExitCode$' -fuzztime 2s ./internal/adapters
    if ($LASTEXITCODE -ne 0) {
        throw "FuzzNormalizeExitCode failed (exit $LASTEXITCODE)"
    }
    & go test -C Cockpit -run '^$' -fuzz '^FuzzSchedulerStateMachine$' -fuzztime 2s ./internal/scheduler
    if ($LASTEXITCODE -ne 0) {
        throw "FuzzSchedulerStateMachine failed (exit $LASTEXITCODE)"
    }
    $PropElapsed = Format-ElapsedSeconds -Timer $Sw
    Write-Host "  Property/Fuzz phase completed in ${PropElapsed}s"

    Write-Host '==> (4/4) TLA+ TLC concurrency model checking (no -deadlock + negative witness SharedBug)'
    $Sw = [System.Diagnostics.Stopwatch]::StartNew()
    $TlaDir = Join-Path $FormalDir 'tla'
    $TlcMetaDir = Join-Path ([System.IO.Path]::GetTempPath()) ('fib-tlc-' + [System.Guid]::NewGuid().ToString('N'))
    $TlcNegDir = Join-Path ([System.IO.Path]::GetTempPath()) ('fib-tlc-neg-' + [System.Guid]::NewGuid().ToString('N'))
    [System.IO.Directory]::CreateDirectory($TlcMetaDir) | Out-Null
    [System.IO.Directory]::CreateDirectory($TlcNegDir) | Out-Null
    Push-Location $TlaDir
    try {
        foreach ($model in @('GCController', 'CockpitScheduler', 'ProcessSupervision')) {
            & $JavaCmd.Source -XX:+UseParallelGC -cp $TlaJar tlc2.TLC -workers auto -metadir $TlcMetaDir -config "$model.cfg" "$model.tla"
            if ($LASTEXITCODE -ne 0) {
                throw "TLC model check failed on $model (exit $LASTEXITCODE)"
            }
        }
        Copy-Item -LiteralPath (Join-Path $TlaDir 'GCController.tla') -Destination (Join-Path $TlcNegDir 'GCController.tla') -Force
        Copy-Item -LiteralPath (Join-Path $TlaDir 'GCController_SharedBug.cfg') -Destination (Join-Path $TlcNegDir 'GCController_SharedBug.cfg') -Force
        $negArgs = ('-XX:+UseParallelGC -cp "{0}" tlc2.TLC -workers auto -metadir "{1}" -config GCController_SharedBug.cfg GCController.tla' -f $TlaJar, $TlcMetaDir)
        $negRes = Invoke-CapturedProcess -FileName $JavaCmd.Source -Arguments $negArgs -WorkingDirectory $TlcNegDir
        if ($negRes.ExitCode -eq 0) {
            throw 'TLC negative witness GCController_SharedBug.cfg passed unexpectedly (expected RestoredWhenIdle counterexample)'
        }
        Write-Host ("  PASS negative witness GCController_SharedBug.cfg (rejected with exit {0})" -f $negRes.ExitCode.ToString($Inv))
    } finally {
        Pop-Location
        if (Test-Path -LiteralPath $TlcMetaDir) {
            [System.IO.Directory]::Delete($TlcMetaDir, $true)
        }
        if (Test-Path -LiteralPath $TlcNegDir) {
            [System.IO.Directory]::Delete($TlcNegDir, $true)
        }
    }
    $TlcElapsed = Format-ElapsedSeconds -Timer $Sw
    Write-Host "  TLC phase completed in ${TlcElapsed}s"

    $TotalTimer.Stop()
    $TotalElapsed = Format-ElapsedSeconds -Timer $TotalTimer
    if ($TotalTimer.Elapsed.TotalSeconds -ge 60.0) {
        throw "Formal gate exceeded 60s budget (${TotalElapsed}s)"
    }
    Write-Host ""
    Write-Host "PASS: verify-formal completed in ${TotalElapsed}s (SMT=${SmtElapsed}s, PBT=${PropElapsed}s, TLC=${TlcElapsed}s; 0 CU / 0 USD)." -ForegroundColor Green
} finally {
    Pop-Location
}
