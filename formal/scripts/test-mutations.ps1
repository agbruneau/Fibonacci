# test-mutations.ps1 - Executes all 14 mandatory mutations in isolated temp dirs (0 repo edits).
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
    throw 'java not found on PATH; OpenJDK 21+ is required.'
}

$env:GOTOOLCHAIN = 'local'
$Inv = [System.Globalization.CultureInfo]::InvariantCulture
$Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$AndOp = '&' + '&'
$OrOp = '|' + '|'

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

function New-MutatedText {
    param(
        [string]$SourcePath,
        [string]$Target,
        [string]$Replacement
    )
    $raw = [System.IO.File]::ReadAllText($SourcePath, $Utf8NoBom)
    $idx = $raw.IndexOf($Target, [System.StringComparison]::Ordinal)
    if ($idx -lt 0) {
        throw "Target snippet not found in ${SourcePath}: $Target"
    }
    $secondIdx = $raw.IndexOf($Target, $idx + $Target.Length, [System.StringComparison]::Ordinal)
    if ($secondIdx -ge 0) {
        throw "Target snippet is ambiguous (appears multiple times) in ${SourcePath}: $Target"
    }
    return $raw.Substring(0, $idx) + $Replacement + $raw.Substring($idx + $Target.Length)
}

function Write-OverlayJson {
    param(
        [string]$OverlayPath,
        [string]$OrigAbsPath,
        [string]$MutAbsPath
    )
    $payload = @{
        Replace = @{
            $OrigAbsPath = $MutAbsPath
        }
    }
    $json = $payload | ConvertTo-Json -Compress
    [System.IO.File]::WriteAllText($OverlayPath, $json, $Utf8NoBom)
}

$WorkTmp = Join-Path ([System.IO.Path]::GetTempPath()) ('fib-mutations-' + [System.Guid]::NewGuid().ToString('N'))
[System.IO.Directory]::CreateDirectory($WorkTmp) | Out-Null

$DetectedCount = 0
$TotalCount = 14

try {
    # Canonicalize RepoRoot casing via FileInfo to match Go's os.Getwd() on Windows.
    $RepoRoot = (Get-Item -LiteralPath $RepoRoot).FullName

    $beforeStatusRes = Invoke-CapturedProcess -FileName 'git' -Arguments 'status --porcelain -- CPU GPU Colab Cockpit' -WorkingDirectory $RepoRoot
    if ($beforeStatusRes.ExitCode -ne 0) {
        throw "git status failed before mutations: $($beforeStatusRes.StdErr)"
    }
    $beforeDiffRes = Invoke-CapturedProcess -FileName 'git' -Arguments 'diff -- CPU GPU Colab Cockpit' -WorkingDirectory $RepoRoot
    if ($beforeDiffRes.ExitCode -ne 0) {
        throw "git diff failed before mutations: $($beforeDiffRes.StdErr)"
    }

    # ---------------------------------------------------------------------
    # M-SMT-1..5: Z3 returns 'sat' on mutated .smt2 AND gen_smt --check rejects mutated Go via --overlay
    # ---------------------------------------------------------------------
    $smtSpecs = @(
        @{
            Id         = 'M-SMT-1'
            SmtFile    = 'formal\smt\ntt_arith.smt2'
            SmtTarget  = '(bvadd diff (bvand (mask_bit (bvand bw (bvnot c))) p)))))'
            SmtReplace = '(bvadd diff (bvand (mask_bit bw) p)))))'
            GoFile     = 'CPU\internal\arith\ntt_primes.go'
            GoTarget   = 'return diff + ((0 - (bw &^ c)) & p)'
            GoReplace  = 'return diff + ((0 - bw) & p)'
        },
        @{
            Id         = 'M-SMT-2'
            SmtFile    = 'formal\smt\ntt_arith.smt2'
            SmtTarget  = "(define-fun nttMulModP1Final ((res (_ BitVec 64))) (_ BitVec 64)`n  (let ((diff (sub64_diff res GO_nttP1 #b0))`n        (bw2  (sub64_borrow res GO_nttP1 #b0)))`n    (bvadd diff (bvand (mask_bit bw2) GO_nttP1))))"
            SmtReplace = "(define-fun nttMulModP1Final ((res (_ BitVec 64))) (_ BitVec 64)`n  res)"
            GoFile     = 'CPU\internal\arith\ntt_primes.go'
            GoTarget   = "`tdiff, bw2 := bits.Sub64(res, nttP1, 0)`n`treturn diff + ((0 - bw2) & nttP1)"
            GoReplace  = "`treturn res"
        },
        @{
            Id         = 'M-SMT-3'
            SmtFile    = 'formal\smt\garner_192.smt2'
            SmtTarget  = "(define-fun garnerCarryStageU ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (uLo (_ BitVec 64)) (uHi (_ BitVec 64))) (_ BitVec 192)`n  (let ((ns0 (add64_sum s0 uLo #b0))`n        (c3  (add64_carry s0 uLo #b0)))`n    (let ((ns1 (add64_sum s1 uHi c3))`n          (c4  (add64_carry s1 uHi c3)))`n      (let ((ns2 (bvadd s2 ((_ zero_extend 63) c4))))`n        (concat ns2 ns1 ns0)))))"
            SmtReplace = "(define-fun garnerCarryStageU ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (uLo (_ BitVec 64)) (uHi (_ BitVec 64))) (_ BitVec 192)`n  (let ((ns0 (add64_sum s0 uLo #b0))`n        (c3  (add64_carry s0 uLo #b0)))`n    (let ((ns1 (add64_sum s1 uHi c3)))`n      (concat s2 ns1 ns0))))"
            GoFile     = 'CPU\internal\arith\ntt_ref.go'
            GoTarget   = "`t`tuHi, uLo := bits.Mul64(x3, nttP12Lo)`n`t`ts0, c = bits.Add64(s0, uLo, 0)`n`t`ts1, c = bits.Add64(s1, uHi, c)`n`t`ts2 += c"
            GoReplace  = "`t`tuHi, uLo := bits.Mul64(x3, nttP12Lo)`n`t`ts0, c = bits.Add64(s0, uLo, 0)`n`t`ts1, _ = bits.Add64(s1, uHi, c)"
        },
        @{
            Id         = 'M-SMT-4'
            SmtFile    = 'formal\smt\oracle_bitlen.smt2'
            SmtTarget  = '(bvsub w2 ((_ zero_extend 63) b1))))))'
            SmtReplace = 'w2)))))'
            GoFile     = 'CPU\internal\cert\oracle.go'
            GoTarget   = 'return w2 - b1'
            GoReplace  = 'return w2'
        },
        @{
            Id         = 'M-SMT-5'
            SmtFile    = 'formal\smt\memory_sat.smt2'
            SmtTarget  = '(ite (bvugt sysBytes maxThirdInt64)'
            SmtReplace = '(ite (bvugt sysBytes (bvadd maxThirdInt64 #x0000000000000001)))'
            GoFile     = 'CPU\internal\fib\gc_control.go'
            GoTarget   = 'if sysBytes > maxThirdInt64 {'
            GoReplace  = 'if sysBytes > maxThirdInt64+1 {'
        }
    )

    foreach ($spec in $smtSpecs) {
        $mutDir = Join-Path $WorkTmp $spec.Id
        [System.IO.Directory]::CreateDirectory($mutDir) | Out-Null

        $origSmt = Join-Path $RepoRoot $spec.SmtFile
        $mutSmt = Join-Path $mutDir ([System.IO.Path]::GetFileName($origSmt))
        $smtText = New-MutatedText -SourcePath $origSmt -Target $spec.SmtTarget -Replacement $spec.SmtReplace
        [System.IO.File]::WriteAllText($mutSmt, $smtText, $Utf8NoBom)

        $z3Res = Invoke-CapturedProcess -FileName $Z3Exe -Arguments ('"' + $mutSmt + '"') -WorkingDirectory $mutDir
        $z3Lines = @($z3Res.StdOut -split "`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' })
        if (-not ($z3Lines -contains 'sat')) {
            throw "$($spec.Id) failed: Z3 did not return 'sat' on mutated $($spec.SmtFile): [$($z3Lines -join ', ')]"
        }

        $origGo = Join-Path $RepoRoot $spec.GoFile
        $mutGo = Join-Path $mutDir ([System.IO.Path]::GetFileName($origGo))
        $goText = New-MutatedText -SourcePath $origGo -Target $spec.GoTarget -Replacement $spec.GoReplace
        [System.IO.File]::WriteAllText($mutGo, $goText, $Utf8NoBom)

        $overlayPath = Join-Path $mutDir 'overlay.json'
        Write-OverlayJson -OverlayPath $overlayPath -OrigAbsPath $origGo -MutAbsPath $mutGo

        $genArgs = 'run formal/smt/gen_smt.go --check --overlay "' + $overlayPath + '"'
        $genRes = Invoke-CapturedProcess -FileName 'go' -Arguments $genArgs -WorkingDirectory $RepoRoot
        if ($genRes.ExitCode -eq 0) {
            throw "$($spec.Id) failed: gen_smt.go --check --overlay did not reject Go AST drift in $($spec.GoFile)"
        }

        $DetectedCount++
        Write-Host ("  DETECTED {0}: Z3=sat + gen_smt AST drift rejected ({1})" -f $spec.Id, $spec.GoFile)
    }

    # ---------------------------------------------------------------------
    # M-PROP-1..4 (CPU rapid via go test -overlay -rapid.nofailfile)
    # M-PROP-5..6 (Cockpit testing.F via go test -overlay)
    # ---------------------------------------------------------------------
    $propSpecs = @(
        @{
            Id         = 'M-PROP-1'
            Module     = 'CPU'
            GoFile     = 'CPU\internal\fibc\merkle.go'
            GoTarget   = 'pushLeafInto(&stackCopy, &count, hashMerkleLeaf(count, b.buf))'
            GoReplace  = 'pushLeafInto(&b.stack, &b.count, hashMerkleLeaf(b.count, b.buf))'
            Pkg        = './internal/fibc'
            RunPattern = '^TestMerkleBuilderRapid$'
            ExtraFlags = '-rapid.nofailfile'
        },
        @{
            Id         = 'M-PROP-2'
            Module     = 'CPU'
            GoFile     = 'CPU\internal\fibc\merkle.go'
            GoTarget   = "`tif proof.ChunkIndex+1 < proof.TotalChunks $AndOp proof.ChunkLen != proof.ChunkBytes {`n`t`treturn fmt.Errorf(`"%w: non-final chunk length %d != %d`", ErrInvalidMerkleProof, proof.ChunkLen, proof.ChunkBytes)`n`t}"
            GoReplace  = "`t// M-PROP-2: non-final chunk length check removed"
            Pkg        = './internal/fibc'
            RunPattern = '^TestMerkleBuilderRapid$'
            ExtraFlags = '-rapid.nofailfile'
        },
        @{
            Id         = 'M-PROP-3'
            Module     = 'CPU'
            GoFile     = 'CPU\internal\fib\gc_control.go'
            GoTarget   = "`tif gcActiveDepth == 0 {`n`t`tgcSavedPercent = debug.SetGCPercent(-1)"
            GoReplace  = "`tif true {`n`t`tgcSavedPercent = debug.SetGCPercent(-1)"
            Pkg        = './internal/fib'
            RunPattern = '^TestGCController_ConcurrentWithGC_PanicSafe$'
            ExtraFlags = ''
        },
        @{
            Id         = 'M-PROP-4'
            Module     = 'CPU'
            GoFile     = 'CPU\internal\fib\gc_control.go'
            GoTarget   = "`tif gcSavedMemLimit != math.MaxInt64 {`n`t`treturn`n`t}"
            GoReplace  = "`t// M-PROP-4: user GOMEMLIMIT guard removed"
            Pkg        = './internal/fib'
            RunPattern = '^TestGCController_WithGC_ModesAndRestoration$'
            ExtraFlags = ''
        },
        @{
            Id         = 'M-PROP-5'
            Module     = 'Cockpit'
            GoFile     = 'Cockpit\internal\adapters\exitnorm.go'
            GoTarget   = "`tif exitCode == 0 $AndOp ctxErr == nil {`n`t`treturn domain.ErrCodeOK`n`t}"
            GoReplace  = "`tif (exitCode == 0 $AndOp ctxErr == nil) $OrOp exitCode == 1 {`n`t`treturn domain.ErrCodeOK`n`t}"
            Pkg        = './internal/adapters'
            RunPattern = '^FuzzNormalizeExitCode$'
            ExtraFlags = ''
        },
        @{
            Id         = 'M-PROP-6'
            Module     = 'Cockpit'
            GoFile     = 'Cockpit\internal\scheduler\scheduler.go'
            GoTarget   = "`tif targetID == domain.TargetGPUCUDA {`n`t`tif err := acquireSem(s.gpuLocalSem); err != nil {`n`t`t`treleaseAll()`n`t`t`treturn nil, err`n`t`t}`n`t}"
            GoReplace  = "`t// M-PROP-6: gpuLocalSem acquisition removed"
            Pkg        = './internal/scheduler'
            RunPattern = '^FuzzSchedulerStateMachine$'
            ExtraFlags = ''
        }
    )

    foreach ($spec in $propSpecs) {
        $mutDir = Join-Path $WorkTmp $spec.Id
        [System.IO.Directory]::CreateDirectory($mutDir) | Out-Null

        $origGo = Join-Path $RepoRoot $spec.GoFile
        $mutGo = Join-Path $mutDir ([System.IO.Path]::GetFileName($origGo))
        $goText = New-MutatedText -SourcePath $origGo -Target $spec.GoTarget -Replacement $spec.GoReplace
        [System.IO.File]::WriteAllText($mutGo, $goText, $Utf8NoBom)

        $overlayPath = Join-Path $mutDir 'overlay.json'
        Write-OverlayJson -OverlayPath $overlayPath -OrigAbsPath $origGo -MutAbsPath $mutGo

        $testArgs = ('test -C {0} -overlay "{1}" -count=1 {2} {3} -run "{4}"' -f $spec.Module, $overlayPath, $spec.ExtraFlags, $spec.Pkg, $spec.RunPattern).Trim()
        $testRes = Invoke-CapturedProcess -FileName 'go' -Arguments $testArgs -WorkingDirectory $RepoRoot
        if ($testRes.ExitCode -eq 0) {
            throw "$($spec.Id) failed: $($spec.RunPattern) passed unexpectedly under mutation ($($spec.GoFile))"
        }

        $DetectedCount++
        Write-Host ("  DETECTED {0}: {1} failed under overlay ({2})" -f $spec.Id, $spec.RunPattern, $spec.GoFile)
    }

    # ---------------------------------------------------------------------
    # M-TLA-1..3: TLC must exit non-zero on mutated .tla in temp folder
    # ---------------------------------------------------------------------
    $tlaSourceDir = Join-Path $FormalDir 'tla'
    $tlaSpecs = @(
        @{
            Id        = 'M-TLA-1'
            TlaFile   = 'GCController.tla'
            CfgFile   = 'GCController.cfg'
            Target    = "    /\ IF gcActiveDepth = 0`n       THEN /\ gcSavedPercent' = gogc`n            /\ gcSavedMemLimit' = curSavedLimit`n            /\ gogc' = -1`n            /\ gcAggressivePending' = (m = `"aggressive`")`n       ELSE /\ UNCHANGED <<gcSavedPercent, gcSavedMemLimit, gogc>>`n            /\ gcAggressivePending' = (gcAggressivePending \/ (m = `"aggressive`"))"
            Replace   = "    /\ gcSavedPercent' = gogc`n    /\ gcSavedMemLimit' = curSavedLimit`n    /\ gogc' = -1`n    /\ gcAggressivePending' = (gcAggressivePending \/ (m = `"aggressive`"))"
        },
        @{
            Id        = 'M-TLA-2'
            TlaFile   = 'CockpitScheduler.tla'
            CfgFile   = 'CockpitScheduler.cfg'
            Target    = "NextPhaseAfterRLock(t) ==`n    IF TargetIsHeavy(t) THEN `"need_heavy`"`n    ELSE IF TargetIsGPUCUDA(t) THEN `"need_gpu`"`n    ELSE IF TargetIsColab(t) THEN `"need_colab`"`n    ELSE `"running`"`n`nNextPhaseAfterHeavy(t) ==`n    IF TargetIsGPUCUDA(t) THEN `"need_gpu`"`n    ELSE IF TargetIsColab(t) THEN `"need_colab`"`n    ELSE `"running`"`n`nNextPhaseAfterGPU(t) ==`n    IF TargetIsColab(t) THEN `"need_colab`"`n    ELSE `"running`""
            Replace   = "NextPhaseAfterRLock(t) ==`n    IF t = `"t2`" THEN `"need_gpu`"`n    ELSE IF TargetIsHeavy(t) THEN `"need_heavy`"`n    ELSE IF TargetIsGPUCUDA(t) THEN `"need_gpu`"`n    ELSE IF TargetIsColab(t) THEN `"need_colab`"`n    ELSE `"running`"`n`nNextPhaseAfterHeavy(t) ==`n    IF t = `"t2`" THEN `"running`"`n    ELSE IF TargetIsGPUCUDA(t) THEN `"need_gpu`"`n    ELSE IF TargetIsColab(t) THEN `"need_colab`"`n    ELSE `"running`"`n`nNextPhaseAfterGPU(t) ==`n    IF t = `"t2`" THEN `"need_heavy`"`n    ELSE IF TargetIsColab(t) THEN `"need_colab`"`n    ELSE `"running`""
        },
        @{
            Id        = 'M-TLA-3'
            TlaFile   = 'ProcessSupervision.tla'
            CfgFile   = 'ProcessSupervision.cfg'
            Target    = "    \/ WSLReceiveEOFAndSIGTERM"
            Replace   = "    \* M-TLA-3: WSLReceiveEOFAndSIGTERM removed"
        }
    )

    foreach ($spec in $tlaSpecs) {
        $mutDir = Join-Path $WorkTmp $spec.Id
        $metaDir = Join-Path $mutDir 'metadir'
        [System.IO.Directory]::CreateDirectory($metaDir) | Out-Null

        foreach ($f in Get-ChildItem -LiteralPath $tlaSourceDir -File) {
            if ($f.Extension -eq '.tla' -or $f.Extension -eq '.cfg') {
                Copy-Item -LiteralPath $f.FullName -Destination (Join-Path $mutDir $f.Name) -Force
            }
        }

        $mutTla = Join-Path $mutDir $spec.TlaFile
        $tlaText = New-MutatedText -SourcePath $mutTla -Target $spec.Target -Replacement $spec.Replace
        [System.IO.File]::WriteAllText($mutTla, $tlaText, $Utf8NoBom)

        $tlcArgs = ('-XX:+UseParallelGC -cp "{0}" tlc2.TLC -workers auto -metadir "{1}" -config "{2}" "{3}"' -f $TlaJar, $metaDir, $spec.CfgFile, $spec.TlaFile)
        $tlcRes = Invoke-CapturedProcess -FileName $JavaCmd.Source -Arguments $tlcArgs -WorkingDirectory $mutDir
        if ($tlcRes.ExitCode -eq 0) {
            throw "$($spec.Id) failed: TLC exited 0 unexpectedly on mutated $($spec.TlaFile)"
        }

        $DetectedCount++
        Write-Host ("  DETECTED {0}: TLC exited {1} with counterexample ({2})" -f $spec.Id, $tlcRes.ExitCode.ToString($Inv), $spec.TlaFile)
    }

    if ($DetectedCount -ne $TotalCount) {
        throw ("Expected {0}/{1} mutations detected, got {2}" -f $TotalCount.ToString($Inv), $TotalCount.ToString($Inv), $DetectedCount.ToString($Inv))
    }

    $afterStatusRes = Invoke-CapturedProcess -FileName 'git' -Arguments 'status --porcelain -- CPU GPU Colab Cockpit' -WorkingDirectory $RepoRoot
    if ($afterStatusRes.ExitCode -ne 0) {
        throw "git status failed after mutations: $($afterStatusRes.StdErr)"
    }
    $afterDiffRes = Invoke-CapturedProcess -FileName 'git' -Arguments 'diff -- CPU GPU Colab Cockpit' -WorkingDirectory $RepoRoot
    if ($afterDiffRes.ExitCode -ne 0) {
        throw "git diff failed after mutations: $($afterDiffRes.StdErr)"
    }
    if ($afterStatusRes.StdOut -cne $beforeStatusRes.StdOut -or $afterDiffRes.StdOut -cne $beforeDiffRes.StdOut) {
        throw "Working tree modified during mutations: $($afterStatusRes.StdOut)"
    }

    Write-Host ""
    Write-Host ("PASS: {0}/{1} mutations detected in isolated temp dir (0 repo modifications)." -f $DetectedCount.ToString($Inv), $TotalCount.ToString($Inv)) -ForegroundColor Green
} finally {
    if (Test-Path -LiteralPath $WorkTmp) {
        [System.IO.Directory]::Delete($WorkTmp, $true)
    }
}
