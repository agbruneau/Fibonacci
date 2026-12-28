#!/usr/bin/env pwsh
# campaign-win.ps1 - Windows PowerShell 5.1 host wrapper for FibTitan trans-tera
# campaigns (`fibtitan campaign` in WSL2) with VHDX sparse enforcement, physical
# VHDX reclamation telemetry (t + 5 s), and optional NVMe SMART TBW telemetry.
#
# Safety invariants:
#   - 0 CU / 0 USD (local workstation or dry-run only)
#   - Pure 7-bit ASCII, UTF-8 without BOM, strict LF, PS 5.1 compatible
#   - Zero shell execution (direct wsl.exe -e <abs_fibtitan> campaign ...)
#   - Fail-closed sparse VHDX check (fsutil sparse queryflag + SparseFile bit)
#   - Fail-closed VHDX reclaim ratio gate (>= 0.90 at t + 5 s after 1T tranche)
#   - Fail-closed TBW guard (SlabDiskTracker primary + optional smartctl -j -A)
#   - Never uses Get-StorageReliabilityCounter (no host write counter in CIM)
#   - Zero residual files in -DryRun when -OutDir is omitted (D-08)
#
# Exit codes:
#   0 - PASS / dry-run OK
#   2 - Usage / invalid arguments
#   3 - Verification / divergence failure (propagated from fibtitan)
#   4 - Runtime / I/O / safety guard tripped (non-sparse VHDX, TBW, reclaim, IO)

param(
    [ValidateSet('A', 'B')]
    [string]$Profile = 'A',
    [string]$Steps = '',
    [switch]$DryRun,
    [uint64]$MaxTbwGib = 2500,
    [double]$MinNvmeGbs = 3.0,
    [string]$SpillDir = '/var/tmp/fibtitan_spill',
    [string]$CheckpointDir = '',
    [string]$OutDir = '',
    [string]$SignKey = '',
    [switch]$Include1TBinE2E,
    [string]$VhdxPath = '',
    [string]$SmartDevice = '',
    [uint64]$LeafLimbs = 0,
    [string]$Distro = '',
    [string]$FibtitanPath = '',
    [string]$Timeout = '',
    [double]$MinReclaimRatio = 0.90,
    [int]$SampleIntervalSec = 5,
    [int]$ReclaimWaitSec = 5
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$Inv = [System.Globalization.CultureInfo]::InvariantCulture
$RepoRoot = Split-Path -Parent $PSScriptRoot
$ExitOK = 0
$ExitUsage = 2
$ExitRuntimeIO = 4
$OneTrillion = [uint64]1000000000000
$BytesPerGiB = 1073741824.0
$SmartDataUnitBytes = 512000.0

if (-not ('FibCampaignNative.Win32File' -as [type])) {
    Add-Type -Namespace 'FibCampaignNative' -Name 'Win32File' -MemberDefinition @'
[DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
public static extern uint GetCompressedFileSizeW(string lpFileName, out uint lpFileSizeHigh);
'@
}

function Write-Diag {
    param([string]$Message)
    [Console]::Error.WriteLine($Message)
}

function Format-InvDouble {
    param(
        [double]$Value,
        [int]$Decimals = 2
    )
    return $Value.ToString(('F' + $Decimals.ToString($Inv)), $Inv)
}

function Get-JsonProp {
    param(
        $Obj,
        [string]$Name,
        $Default = $null
    )
    if ($null -eq $Obj) {
        return $Default
    }
    $prop = $Obj.PSObject.Properties[$Name]
    if ($null -eq $prop) {
        return $Default
    }
    return $prop.Value
}

function Test-HasControlChar {
    param([string]$Value)
    if ([string]::IsNullOrEmpty($Value)) {
        return $false
    }
    foreach ($ch in $Value.ToCharArray()) {
        if ([int]$ch -lt 32 -or [int]$ch -eq 127) {
            return $true
        }
    }
    return $false
}

function Write-Utf8LfAtomic {
    param(
        [string]$Path,
        [string]$Content
    )
    $parent = Split-Path -Parent $Path
    if (-not [string]::IsNullOrEmpty($parent) -and -not (Test-Path -LiteralPath $parent)) {
        New-Item -ItemType Directory -Force -Path $parent | Out-Null
    }
    $normalized = $Content.Replace("`r`n", "`n").Replace("`r", "`n")
    if (-not $normalized.EndsWith("`n", [System.StringComparison]::Ordinal)) {
        $normalized = $normalized + "`n"
    }
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    $tmpPath = $Path + '.tmp.' + [System.Guid]::NewGuid().ToString('N')
    try {
        [System.IO.File]::WriteAllText($tmpPath, $normalized, $utf8NoBom)
        if (Test-Path -LiteralPath $Path) {
            [System.IO.File]::Replace($tmpPath, $Path, $null)
        } else {
            [System.IO.File]::Move($tmpPath, $Path)
        }
    } catch {
        if (Test-Path -LiteralPath $tmpPath) {
            Remove-Item -Force -LiteralPath $tmpPath -ErrorAction SilentlyContinue
        }
        throw
    }
}

function Convert-WindowsPathToWsl {
    param([string]$PathValue)
    if ([string]::IsNullOrWhiteSpace($PathValue)) {
        return ''
    }
    if (Test-HasControlChar $PathValue) {
        throw "Invalid path containing control characters: $PathValue"
    }
    if ($PathValue.StartsWith('/', [System.StringComparison]::Ordinal)) {
        return $PathValue
    }
    $full = [System.IO.Path]::GetFullPath($PathValue)
    if ($full -match '^([A-Za-z]):\\(.*)$') {
        $drive = $Matches[1].ToLowerInvariant()
        $rest = $Matches[2].Replace('\', '/')
        if ([string]::IsNullOrEmpty($rest)) {
            return ('/mnt/' + $drive)
        }
        return ('/mnt/' + $drive + '/' + $rest)
    }
    throw "Cannot convert non-drive Windows path to WSL path: $PathValue"
}

function Format-Win32Arg {
    param([string]$Arg)
    if ($null -eq $Arg -or $Arg.Length -eq 0) {
        return '""'
    }
    if ($Arg -notmatch '[\s"]') {
        return $Arg
    }
    $sb = New-Object System.Text.StringBuilder
    [void]$sb.Append('"')
    $backslashes = 0
    foreach ($ch in $Arg.ToCharArray()) {
        if ($ch -eq '\') {
            $backslashes++
        } elseif ($ch -eq '"') {
            [void]$sb.Append('\', ($backslashes * 2) + 1)
            [void]$sb.Append('"')
            $backslashes = 0
        } else {
            if ($backslashes -gt 0) {
                [void]$sb.Append('\', $backslashes)
                $backslashes = 0
            }
            [void]$sb.Append($ch)
        }
    }
    if ($backslashes -gt 0) {
        [void]$sb.Append('\', $backslashes * 2)
    }
    [void]$sb.Append('"')
    return $sb.ToString()
}

function Join-Win32Args {
    param([string[]]$ArgList)
    $formatted = New-Object System.Collections.Generic.List[string]
    foreach ($a in @($ArgList)) {
        $formatted.Add((Format-Win32Arg $a))
    }
    return ($formatted.ToArray() -join ' ')
}

function Strip-Win32ExtendedPrefix {
    param([string]$PathValue)
    if ([string]::IsNullOrEmpty($PathValue)) {
        return ''
    }
    if ($PathValue.StartsWith('\\?\', [System.StringComparison]::Ordinal)) {
        return $PathValue.Substring(4)
    }
    return $PathValue
}

function Resolve-WslVhdxPath {
    param(
        [string]$ExplicitPath,
        [string]$DistroName
    )
    if (-not [string]::IsNullOrWhiteSpace($ExplicitPath)) {
        $resolved = [System.IO.Path]::GetFullPath($ExplicitPath)
        if (-not (Test-Path -LiteralPath $resolved -PathType Leaf)) {
            return $null
        }
        return $resolved
    }

    $lxssRoot = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Lxss'
    if (Test-Path -LiteralPath $lxssRoot) {
        $defaultGuid = ''
        $rootProps = Get-ItemProperty -LiteralPath $lxssRoot -ErrorAction SilentlyContinue
        if ($null -ne $rootProps -and $null -ne $rootProps.PSObject.Properties['DefaultDistribution']) {
            $defaultGuid = [string]$rootProps.DefaultDistribution
        }

        $entries = @(Get-ChildItem -LiteralPath $lxssRoot -ErrorAction SilentlyContinue)
        $ordered = New-Object System.Collections.Generic.List[object]

        foreach ($entry in $entries) {
            $p = Get-ItemProperty -LiteralPath $entry.PSPath -ErrorAction SilentlyContinue
            if ($null -eq $p) { continue }
            $dName = [string](Get-JsonProp -Obj $p -Name 'DistributionName' -Default '')
            $baseRaw = [string](Get-JsonProp -Obj $p -Name 'BasePath' -Default '')
            if ([string]::IsNullOrWhiteSpace($baseRaw)) { continue }
            $baseClean = Strip-Win32ExtendedPrefix $baseRaw
            $vhdx = Join-Path $baseClean 'ext4.vhdx'
            if (-not (Test-Path -LiteralPath $vhdx -PathType Leaf)) { continue }

            $isMatch = $false
            if (-not [string]::IsNullOrWhiteSpace($DistroName)) {
                $isMatch = ($dName.Equals($DistroName, [System.StringComparison]::OrdinalIgnoreCase))
            } elseif (-not [string]::IsNullOrWhiteSpace($defaultGuid)) {
                $isMatch = ($entry.PSChildName.Equals($defaultGuid, [System.StringComparison]::OrdinalIgnoreCase))
            }

            if ($isMatch) {
                return $vhdx
            }
            $ordered.Add($vhdx)
        }

        if ([string]::IsNullOrWhiteSpace($DistroName) -and $ordered.Count -gt 0) {
            return $ordered[0]
        }
    }

    if ([string]::IsNullOrWhiteSpace($DistroName) -and -not [string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
        foreach ($sub in @('wsl', 'Packages')) {
            $rootDir = Join-Path $env:LOCALAPPDATA $sub
            if (-not (Test-Path -LiteralPath $rootDir)) { continue }
            $found = @(Get-ChildItem -LiteralPath $rootDir -Filter 'ext4.vhdx' -Recurse -Depth 3 -ErrorAction SilentlyContinue)
            if ($found.Count -gt 0) {
                return $found[0].FullName
            }
        }
    }

    return $null
}

function Test-VhdxSparseFailClosed {
    param([string]$Path)
    $fsutilExe = Join-Path $env:SystemRoot 'System32\fsutil.exe'
    if (-not (Test-Path -LiteralPath $fsutilExe -PathType Leaf)) {
        $cmd = Get-Command fsutil.exe -ErrorAction SilentlyContinue
        if ($null -eq $cmd) {
            return [ordered]@{
                IsSparse     = $false
                ExitCode     = 1
                FsutilOutput = 'fsutil.exe not found'
            }
        }
        $fsutilExe = $cmd.Source
    }

    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $fsutilExe
    $psi.Arguments = Join-Win32Args @('sparse', 'queryflag', $Path)
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true

    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $psi
    [void]$proc.Start()
    $outTask = $proc.StandardOutput.ReadToEndAsync()
    $errTask = $proc.StandardError.ReadToEndAsync()
    $proc.WaitForExit()
    $outText = ($outTask.GetAwaiter().GetResult() + ' ' + $errTask.GetAwaiter().GetResult()).Trim()
    $exitCode = $proc.ExitCode
    $proc.Dispose()

    if ($exitCode -ne 0) {
        return [ordered]@{
            IsSparse     = $false
            ExitCode     = $exitCode
            FsutilOutput = $outText
        }
    }

    # Locale-independent Win32 attribute bitmask check (works on EN/FR/any Windows UI language).
    $attrs = [System.IO.File]::GetAttributes($Path)
    $hasSparseBit = (($attrs -band [System.IO.FileAttributes]::SparseFile) -ne 0)

    return [ordered]@{
        IsSparse     = $hasSparseBit
        ExitCode     = $exitCode
        FsutilOutput = $outText
    }
}

function Get-FilePhysicalBytes {
    param([string]$Path)
    [uint32]$hi = 0
    $lo = [FibCampaignNative.Win32File]::GetCompressedFileSizeW($Path, [ref]$hi)
    $winErr = [System.Runtime.InteropServices.Marshal]::GetLastWin32Error()
    if ($lo -eq [uint32]::MaxValue -and $winErr -ne 0) {
        throw ("GetCompressedFileSizeW failed on '{0}' with Win32 error {1}" -f $Path, $winErr)
    }
    $high64 = ([uint64]$hi) * ([uint64]4294967296)
    return ($high64 + [uint64]$lo)
}

function Invoke-ProcessCapture {
    param(
        [string]$FileName,
        [string[]]$ArgList
    )
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $FileName
    $psi.Arguments = Join-Win32Args $ArgList
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = New-Object System.Text.UTF8Encoding($false)
    $psi.StandardErrorEncoding = New-Object System.Text.UTF8Encoding($false)
    $psi.CreateNoWindow = $true

    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $psi
    [void]$proc.Start()
    $outTask = $proc.StandardOutput.ReadToEndAsync()
    $errTask = $proc.StandardError.ReadToEndAsync()
    $proc.WaitForExit()
    $res = [ordered]@{
        ExitCode = $proc.ExitCode
        Stdout   = $outTask.GetAwaiter().GetResult()
        Stderr   = $errTask.GetAwaiter().GetResult()
    }
    $proc.Dispose()
    return $res
}

function Read-SmartNvmeWrittenGiB {
    param([string]$Device)
    $fallback = [ordered]@{
        Available  = $false
        WrittenGiB = 0.0
        Device     = ''
    }

    $smartCmd = Get-Command smartctl -ErrorAction SilentlyContinue
    if ($null -eq $smartCmd) {
        return $fallback
    }
    $smartExe = $smartCmd.Source

    $targetDev = $Device
    if ([string]::IsNullOrWhiteSpace($targetDev)) {
        try {
            $scan = Invoke-ProcessCapture -FileName $smartExe -ArgList @('-j', '--scan-open')
            if (-not [string]::IsNullOrWhiteSpace($scan.Stdout)) {
                $scanJson = $scan.Stdout | ConvertFrom-Json
                $devs = @(Get-JsonProp -Obj $scanJson -Name 'devices' -Default @())
                foreach ($d in $devs) {
                    $dType = [string](Get-JsonProp -Obj $d -Name 'type' -Default '')
                    $dName = [string](Get-JsonProp -Obj $d -Name 'name' -Default '')
                    if ($dType -match 'nvme' -and -not [string]::IsNullOrWhiteSpace($dName)) {
                        $targetDev = $dName
                        break
                    }
                }
                if ([string]::IsNullOrWhiteSpace($targetDev) -and $devs.Count -gt 0) {
                    $targetDev = [string](Get-JsonProp -Obj $devs[0] -Name 'name' -Default '')
                }
            }
        } catch {
            return $fallback
        }
    }

    if ([string]::IsNullOrWhiteSpace($targetDev)) {
        return $fallback
    }

    try {
        $probe = Invoke-ProcessCapture -FileName $smartExe -ArgList @('-j', '-A', $targetDev)
        if ([string]::IsNullOrWhiteSpace($probe.Stdout)) {
            return $fallback
        }
        $doc = $probe.Stdout | ConvertFrom-Json
        $nvmeLog = Get-JsonProp -Obj $doc -Name 'nvme_smart_health_information_log' -Default $null
        if ($null -eq $nvmeLog) {
            return $fallback
        }
        $unitsRaw = Get-JsonProp -Obj $nvmeLog -Name 'data_units_written' -Default $null
        if ($null -eq $unitsRaw) {
            return $fallback
        }
        $unitsDouble = [double]::Parse(([string]$unitsRaw), $Inv)
        if ([double]::IsNaN($unitsDouble) -or [double]::IsInfinity($unitsDouble) -or $unitsDouble -lt 0.0) {
            return $fallback
        }
        $gib = ($unitsDouble * $SmartDataUnitBytes) / $BytesPerGiB
        return [ordered]@{
            Available  = $true
            WrittenGiB = [math]::Round($gib, 4)
            Device     = $targetDev
        }
    } catch {
        return $fallback
    }
}

function Parse-StepIndex {
    param([string]$Token)
    $t = $Token.Trim()
    if ([string]::IsNullOrEmpty($t)) {
        throw 'Empty step token in -Steps'
    }
    if ($t -match '^([0-9]+)([KkMmBbTt]?)$') {
        $num = [uint64]::Parse($Matches[1], $Inv)
        $suf = $Matches[2].ToUpperInvariant()
        switch ($suf) {
            ''  { return $num }
            'K' { return ($num * [uint64]1000) }
            'M' { return ($num * [uint64]1000000) }
            'B' { return ($num * [uint64]1000000000) }
            'T' { return ($num * [uint64]1000000000000) }
        }
    }
    throw ("Invalid step token '{0}'" -f $Token)
}

function Split-CampaignTranches {
    param(
        [string]$ProfileName,
        [string]$StepsCsv,
        [bool]$IsDryRun
    )
    $effectiveCsv = $StepsCsv.Trim()
    if ([string]::IsNullOrEmpty($effectiveCsv)) {
        if ($ProfileName -eq 'A') {
            $effectiveCsv = '250B,500B,1T,1500B,2T,2420B'
        } else {
            $effectiveCsv = '3210B,4T,4390B'
        }
    }

    $tokens = New-Object System.Collections.Generic.List[string]
    foreach ($part in $effectiveCsv.Split(',')) {
        $trimmed = $part.Trim()
        if (-not [string]::IsNullOrEmpty($trimmed)) {
            [void](Parse-StepIndex $trimmed)
            $tokens.Add($trimmed)
        }
    }
    if ($tokens.Count -eq 0) {
        throw 'No valid steps provided'
    }

    if ($IsDryRun -or $ProfileName -ne 'A') {
        $single = [ordered]@{
            Name         = 'single'
            StepsCsv     = ($tokens.ToArray() -join ',')
            ContainsOneT = $true
        }
        return $single
    }

    $tranche1 = New-Object System.Collections.Generic.List[string]
    $tranche2 = New-Object System.Collections.Generic.List[string]
    $tranche1Has1T = $false
    foreach ($tok in $tokens) {
        $val = Parse-StepIndex $tok
        if ($val -le $OneTrillion) {
            $tranche1.Add($tok)
            if ($val -eq $OneTrillion) {
                $tranche1Has1T = $true
            }
        } else {
            $tranche2.Add($tok)
        }
    }

    if ($tranche1.Count -gt 0 -and $tranche2.Count -gt 0) {
        $t1 = [ordered]@{
            Name         = 'tranche1_le_1T'
            StepsCsv     = ($tranche1.ToArray() -join ',')
            ContainsOneT = $tranche1Has1T
        }
        $t2 = [ordered]@{
            Name         = 'tranche2_gt_1T'
            StepsCsv     = ($tranche2.ToArray() -join ',')
            ContainsOneT = $false
        }
        return @($t1, $t2)
    }

    $only = [ordered]@{
        Name         = 'single'
        StepsCsv     = ($tokens.ToArray() -join ',')
        ContainsOneT = ($tranche1Has1T -or $tokens.Count -gt 0)
    }
    return $only
}

function Build-WslPrefixArgs {
    param([string]$DistroName)
    $list = New-Object System.Collections.Generic.List[string]
    if (-not [string]::IsNullOrWhiteSpace($DistroName)) {
        $list.Add('-d')
        $list.Add($DistroName)
    }
    $list.Add('-e')
    return , $list
}

function Build-FibtitanCampaignArgs {
    param(
        [string]$DistroName,
        [string]$FibtitanWslPath,
        [string]$ProfileName,
        [string]$StepsCsv,
        [bool]$IsDryRun,
        [uint64]$MaxTbwGiBVal,
        [double]$MinNvmeGbsVal,
        [string]$SpillDirWsl,
        [string]$CheckpointDirWsl,
        [string]$OutDirWsl,
        [string]$SignKeyWsl,
        [bool]$Use1TBinE2E,
        [uint64]$LeafLimbsVal,
        [string]$TimeoutVal
    )
    $argsList = Build-WslPrefixArgs -DistroName $DistroName
    $argsList.Add($FibtitanWslPath)
    $argsList.Add('campaign')
    $argsList.Add('--profile')
    $argsList.Add($ProfileName)
    if (-not [string]::IsNullOrWhiteSpace($StepsCsv)) {
        $argsList.Add('--steps')
        $argsList.Add($StepsCsv)
    }
    if ($IsDryRun) {
        $argsList.Add('--dry-run')
    }
    $argsList.Add('--max-tbw-gib')
    $argsList.Add($MaxTbwGiBVal.ToString($Inv))
    $argsList.Add('--min-nvme-gbs')
    $argsList.Add((Format-InvDouble -Value $MinNvmeGbsVal -Decimals 3))
    if (-not [string]::IsNullOrWhiteSpace($SpillDirWsl)) {
        $argsList.Add('--spill-dir')
        $argsList.Add($SpillDirWsl)
    }
    if (-not [string]::IsNullOrWhiteSpace($CheckpointDirWsl)) {
        $argsList.Add('--checkpoint-dir')
        $argsList.Add($CheckpointDirWsl)
    }
    if (-not [string]::IsNullOrWhiteSpace($OutDirWsl)) {
        $argsList.Add('--out-dir')
        $argsList.Add($OutDirWsl)
    }
    if (-not [string]::IsNullOrWhiteSpace($SignKeyWsl)) {
        $argsList.Add('--sign-key')
        $argsList.Add($SignKeyWsl)
    }
    if ($Use1TBinE2E) {
        $argsList.Add('--include-1t-bin-e2e')
    }
    if ($LeafLimbsVal -gt 0) {
        $argsList.Add('--leaf-limbs')
        $argsList.Add($LeafLimbsVal.ToString($Inv))
    }
    if (-not [string]::IsNullOrWhiteSpace($TimeoutVal)) {
        $argsList.Add('--timeout')
        $argsList.Add($TimeoutVal)
    }
    $argsList.Add('--json')
    return , $argsList.ToArray()
}

function Invoke-WslCampaignWithSampling {
    param(
        [string]$WslExe,
        [string[]]$ArgList,
        [string]$VhdxFile,
        [int]$IntervalSec,
        [uint64]$InitialPeakBytes
    )
    $peak = $InitialPeakBytes
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $WslExe
    $psi.Arguments = Join-Win32Args $ArgList
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = New-Object System.Text.UTF8Encoding($false)
    $psi.StandardErrorEncoding = New-Object System.Text.UTF8Encoding($false)
    $psi.CreateNoWindow = $true

    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $psi
    [void]$proc.Start()

    $outTask = $proc.StandardOutput.ReadToEndAsync()
    $errTask = $proc.StandardError.ReadToEndAsync()

    $waitMs = [math]::Max(500, $IntervalSec * 1000)
    while (-not $proc.WaitForExit($waitMs)) {
        $cur = Get-FilePhysicalBytes -Path $VhdxFile
        if ($cur -gt $peak) {
            $peak = $cur
        }
    }
    $curEnd = Get-FilePhysicalBytes -Path $VhdxFile
    if ($curEnd -gt $peak) {
        $peak = $curEnd
    }

    $stdout = $outTask.GetAwaiter().GetResult()
    $stderr = $errTask.GetAwaiter().GetResult()
    $code = $proc.ExitCode
    $proc.Dispose()

    return [ordered]@{
        ExitCode      = $code
        Stdout        = $stdout
        Stderr        = $stderr
        VhdxPeakBytes = $peak
    }
}

function Compute-ReclaimRatio {
    param(
        [uint64]$BeforeBytes,
        [uint64]$PeakBytes,
        [uint64]$AfterBytes
    )
    if ($PeakBytes -le $BeforeBytes) {
        return 1.0
    }
    $growth = [double]($PeakBytes - $BeforeBytes)
    $reclaimed = [double]$PeakBytes - [double]$AfterBytes
    $ratio = $reclaimed / $growth
    return [math]::Round($ratio, 4)
}

function Parse-UInt64Field {
    param(
        $Value,
        [uint64]$Default = 0
    )
    if ($null -eq $Value) {
        return $Default
    }
    $str = ([string]$Value).Trim()
    if ([string]::IsNullOrEmpty($str)) {
        return $Default
    }
    [uint64]$parsed = 0
    if ([uint64]::TryParse($str, [System.Globalization.NumberStyles]::Integer, $Inv, [ref]$parsed)) {
        return $parsed
    }
    return $Default
}

function Format-BytesGiB {
    param([uint64]$Bytes)
    return (Format-InvDouble -Value ([double]$Bytes / $BytesPerGiB) -Decimals 2)
}

function Format-CampaignMarkdown {
    param($Report)
    # Build canonical [MESURE] tag with E-acute using pure 7-bit ASCII source.
    $mesureTag = '[MESUR' + [char]0x00C9 + ']'
    $sb = New-Object System.Text.StringBuilder
    [void]$sb.AppendLine('# FibTitan Campaign Report ' + $mesureTag)
    [void]$sb.AppendLine('')
    [void]$sb.AppendLine('- **Schema**: `' + $Report['schema_version'] + '`')
    [void]$sb.AppendLine('- **Profile**: `' + $Report['profile'] + '` | **Dry-Run**: `' + $Report['dry_run'].ToString().ToLowerInvariant() + '` | **Overall**: `' + $Report['overall_status'] + '`')
    [void]$sb.AppendLine('- **Started at**: `' + $Report['started_at'] + '` | **Local CU Cost**: `0`')
    if ($Report.Contains('stop_reason') -and -not [string]::IsNullOrWhiteSpace([string]$Report['stop_reason'])) {
        [void]$sb.AppendLine('- **Stop reason**: `' + [string]$Report['stop_reason'] + '`')
    }
    [void]$sb.AppendLine('')

    $ht = $Report['host_telemetry']
    $bBefore = Parse-UInt64Field $ht['vhdx_phys_before_bytes']
    $bPeak = Parse-UInt64Field $ht['vhdx_phys_peak_bytes']
    $bAfter = Parse-UInt64Field $ht['vhdx_phys_after_bytes']

    [void]$sb.AppendLine('## Host Telemetry (Windows / WSL2 VHDX / SMART)')
    [void]$sb.AppendLine('')
    [void]$sb.AppendLine('| Metric | Value |')
    [void]$sb.AppendLine('|---|---|')
    [void]$sb.AppendLine('| `sparse_vhdx_ok` | `' + $ht['sparse_vhdx_ok'].ToString().ToLowerInvariant() + '` |')
    [void]$sb.AppendLine('| `VHDX_Phys_before` | `' + (Format-BytesGiB $bBefore) + ' GiB` (`' + $ht['vhdx_phys_before_bytes'] + ' B`) |')
    [void]$sb.AppendLine('| `VHDX_Phys_peak` | `' + (Format-BytesGiB $bPeak) + ' GiB` (`' + $ht['vhdx_phys_peak_bytes'] + ' B`) |')
    [void]$sb.AppendLine('| `VHDX_Phys_after` (t+5s) | `' + (Format-BytesGiB $bAfter) + ' GiB` (`' + $ht['vhdx_phys_after_bytes'] + ' B`) |')
    [void]$sb.AppendLine('| `vhdx_reclaim_ratio` | `' + (Format-InvDouble -Value ([double]$ht['vhdx_reclaim_ratio']) -Decimals 4) + '` |')
    [void]$sb.AppendLine('| `smart_available` | `' + $ht['smart_available'].ToString().ToLowerInvariant() + '` |')
    [void]$sb.AppendLine('| `smart_written_before_gib` / `after_gib` | `' + (Format-InvDouble -Value ([double]$ht['smart_written_before_gib']) -Decimals 4) + '` / `' + (Format-InvDouble -Value ([double]$ht['smart_written_after_gib']) -Decimals 4) + ' GiB` |')
    [void]$sb.AppendLine('| `max_tbw_gib` | `' + (Format-InvDouble -Value ([double]$ht['max_tbw_gib']) -Decimals 2) + ' GiB` |')
    [void]$sb.AppendLine('')

    [void]$sb.AppendLine('## Steps ' + $mesureTag)
    [void]$sb.AppendLine('')
    [void]$sb.AppendLine('| N | Regime | Compact | IO Backend | Status | Elapsed (ms) | Peak RAM (GiB) | Peak Disk (GiB) | Write (GiB) | IO (GB/s) | Residual (B) | Verified |')
    [void]$sb.AppendLine('|---|---|---|---|---|---:|---:|---:|---:|---:|---:|---|')
    foreach ($s in @($Report['steps'])) {
        $sN = [string](Get-JsonProp -Obj $s -Name 'n' -Default '')
        $sReg = [string](Get-JsonProp -Obj $s -Name 'regime' -Default '-')
        $sCmp = [string](Get-JsonProp -Obj $s -Name 'compact' -Default 'off')
        $sIo = [string](Get-JsonProp -Obj $s -Name 'io_backend_mode' -Default '-')
        $sSt = [string](Get-JsonProp -Obj $s -Name 'status' -Default '-')
        $sEl = [string](Get-JsonProp -Obj $s -Name 'elapsed_ms' -Default '0')
        $sRam = Format-BytesGiB (Parse-UInt64Field (Get-JsonProp -Obj $s -Name 'peak_ram_bytes' -Default '0'))
        $sDisk = Format-BytesGiB (Parse-UInt64Field (Get-JsonProp -Obj $s -Name 'peak_disk_bytes' -Default '0'))
        $sWrt = Format-BytesGiB (Parse-UInt64Field (Get-JsonProp -Obj $s -Name 'total_write_bytes' -Default '0'))
        $sGbsRaw = Get-JsonProp -Obj $s -Name 'sustained_io_gbs' -Default 0.0
        $sGbs = Format-InvDouble -Value ([double]$sGbsRaw) -Decimals 2
        $sRes = [string](Get-JsonProp -Obj $s -Name 'residual_bytes' -Default '0')
        $sVer = [string](Get-JsonProp -Obj $s -Name 'verified' -Default $false)
        [void]$sb.AppendLine(('| `{0}` | `{1}` | `{2}` | `{3}` | `{4}` | `{5}` | `{6}` | `{7}` | `{8}` | `{9}` | `{10}` | `{11}` |' -f $sN, $sReg, $sCmp, $sIo, $sSt, $sEl, $sRam, $sDisk, $sWrt, $sGbs, $sRes, $sVer.ToLowerInvariant()))
    }
    return $sb.ToString()
}

# -----------------------------------------------------------------------------
# Main entry point
# -----------------------------------------------------------------------------

# 1. Validate arguments fail-closed (ExitUsage = 2).
if ($MaxTbwGib -eq 0) {
    Write-Diag 'FAIL: -MaxTbwGib must be > 0'
    exit $ExitUsage
}
if ([double]::IsNaN($MinNvmeGbs) -or [double]::IsInfinity($MinNvmeGbs) -or $MinNvmeGbs -le 0.0) {
    Write-Diag 'FAIL: -MinNvmeGbs must be finite and > 0'
    exit $ExitUsage
}
if ([double]::IsNaN($MinReclaimRatio) -or [double]::IsInfinity($MinReclaimRatio) -or $MinReclaimRatio -le 0.0 -or $MinReclaimRatio -gt 1.0) {
    Write-Diag 'FAIL: -MinReclaimRatio must be in (0, 1]'
    exit $ExitUsage
}
if ($SampleIntervalSec -lt 1 -or $ReclaimWaitSec -lt 0) {
    Write-Diag 'FAIL: -SampleIntervalSec must be >= 1 and -ReclaimWaitSec must be >= 0'
    exit $ExitUsage
}
foreach ($strVal in @($Steps, $SpillDir, $CheckpointDir, $OutDir, $SignKey, $VhdxPath, $SmartDevice, $Distro, $FibtitanPath, $Timeout)) {
    if (Test-HasControlChar $strVal) {
        Write-Diag 'FAIL: parameter contains forbidden control characters'
        exit $ExitUsage
    }
}

try {
    $tranches = @(Split-CampaignTranches -ProfileName $Profile -StepsCsv $Steps -IsDryRun ([bool]$DryRun))
} catch {
    Write-Diag ('FAIL: ' + $_.Exception.Message)
    exit $ExitUsage
}

# 2. Resolve VHDX path and enforce sparse flag FAIL-CLOSED (ExitRuntimeIO = 4).
$resolvedVhdx = Resolve-WslVhdxPath -ExplicitPath $VhdxPath -DistroName $Distro
if ([string]::IsNullOrWhiteSpace($resolvedVhdx)) {
    Write-Diag 'FAIL: unable to locate WSL2 ext4.vhdx; specify -VhdxPath explicitly'
    exit $ExitRuntimeIO
}

$sparseCheck = Test-VhdxSparseFailClosed -Path $resolvedVhdx
if (-not $sparseCheck['IsSparse']) {
    Write-Diag ('FAIL: WSL2 VHDX is NOT sparse (fail-closed exit 4): path={0} fsutil_exit={1} detail={2}' -f $resolvedVhdx, $sparseCheck['ExitCode'], $sparseCheck['FsutilOutput'])
    exit $ExitRuntimeIO
}

# 3. Resolve wsl.exe and Linux fibtitan binary without shell (SEC-EXEC-01).
$wslExe = Join-Path $env:SystemRoot 'System32\wsl.exe'
if (-not (Test-Path -LiteralPath $wslExe -PathType Leaf)) {
    $wslCmd = Get-Command wsl.exe -ErrorAction SilentlyContinue
    if ($null -eq $wslCmd) {
        Write-Diag 'FAIL: wsl.exe not found on host'
        exit $ExitRuntimeIO
    }
    $wslExe = $wslCmd.Source
}

$fibtitanWsl = $FibtitanPath.Trim()
if ([string]::IsNullOrEmpty($fibtitanWsl)) {
    $wslRepoRoot = Convert-WindowsPathToWsl $RepoRoot
    $fibtitanWsl = $wslRepoRoot + '/GPU/build/fibtitan'
}
if (-not $fibtitanWsl.StartsWith('/', [System.StringComparison]::Ordinal)) {
    Write-Diag ('FAIL: -FibtitanPath must be an absolute Linux path inside WSL2: ' + $fibtitanWsl)
    exit $ExitUsage
}

$testBinArgs = Build-WslPrefixArgs -DistroName $Distro
$testBinArgs.Add('/usr/bin/test')
$testBinArgs.Add('-x')
$testBinArgs.Add($fibtitanWsl)
$binProbe = Invoke-ProcessCapture -FileName $wslExe -ArgList $testBinArgs.ToArray()
if ($binProbe['ExitCode'] -ne 0) {
    Write-Diag ('FAIL: Linux fibtitan binary is missing or not executable in WSL2: ' + $fibtitanWsl + ' (build with: make -C GPU build)')
    exit $ExitRuntimeIO
}

# Convert optional host paths to WSL paths.
$outDirWsl = ''
if (-not [string]::IsNullOrWhiteSpace($OutDir)) {
    $outDirFull = [System.IO.Path]::GetFullPath($OutDir)
    if (-not (Test-Path -LiteralPath $outDirFull)) {
        New-Item -ItemType Directory -Force -Path $outDirFull | Out-Null
    }
    $outDirWsl = Convert-WindowsPathToWsl $outDirFull
}
$signKeyWsl = ''
if (-not [string]::IsNullOrWhiteSpace($SignKey)) {
    $signKeyWsl = Convert-WindowsPathToWsl $SignKey
}

# 4. Baseline host telemetry (VHDX physical bytes + optional NVMe SMART).
$startedAt = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ', $Inv)
$vhdxBefore = Get-FilePhysicalBytes -Path $resolvedVhdx
$vhdxPeak = $vhdxBefore
$smartBefore = Read-SmartNvmeWrittenGiB -Device $SmartDevice
$smartAfter = $smartBefore

# 5. Execute tranche(s) sequentially via wsl.exe -e <abs_fibtitan> campaign ...
$mergedSteps = New-Object System.Collections.ArrayList
$cumWriteBytes = [uint64]0
$overallStatus = 'PASS'
$stopReason = ''
$finalExitCode = $ExitOK
$firstSchema = 'fibtitan-campaign-v1'
$firstStarted = $startedAt

for ($tIdx = 0; $tIdx -lt $tranches.Count; $tIdx++) {
    $tr = $tranches[$tIdx]
    $remainingTbw = $MaxTbwGib
    if ($cumWriteBytes -gt 0) {
        $usedGiB = [uint64][math]::Ceiling([double]$cumWriteBytes / $BytesPerGiB)
        if ($usedGiB -ge $MaxTbwGib) {
            $overallStatus = 'FAIL'
            $stopReason = ('cumulative SlabDiskTracker writes ({0} GiB) reached max_tbw_gib ({1} GiB) before {2}' -f $usedGiB.ToString($Inv), $MaxTbwGib.ToString($Inv), $tr['Name'])
            $finalExitCode = $ExitRuntimeIO
            break
        }
        $remainingTbw = $MaxTbwGib - $usedGiB
    }

    $use1TE2E = ([bool]$Include1TBinE2E -and [bool]$tr['ContainsOneT'])
    $wslArgs = Build-FibtitanCampaignArgs `
        -DistroName $Distro `
        -FibtitanWslPath $fibtitanWsl `
        -ProfileName $Profile `
        -StepsCsv $tr['StepsCsv'] `
        -IsDryRun ([bool]$DryRun) `
        -MaxTbwGiBVal $remainingTbw `
        -MinNvmeGbsVal $MinNvmeGbs `
        -SpillDirWsl $SpillDir `
        -CheckpointDirWsl $CheckpointDir `
        -OutDirWsl $outDirWsl `
        -SignKeyWsl $signKeyWsl `
        -Use1TBinE2E $use1TE2E `
        -LeafLimbsVal $LeafLimbs `
        -TimeoutVal $Timeout

    $runRes = Invoke-WslCampaignWithSampling `
        -WslExe $wslExe `
        -ArgList $wslArgs `
        -VhdxFile $resolvedVhdx `
        -IntervalSec $SampleIntervalSec `
        -InitialPeakBytes $vhdxPeak

    $vhdxPeak = $runRes['VhdxPeakBytes']
    if (-not [string]::IsNullOrWhiteSpace($runRes['Stderr'])) {
        Write-Diag $runRes['Stderr'].TrimEnd()
    }

    $parsedDoc = $null
    if (-not [string]::IsNullOrWhiteSpace($runRes['Stdout'])) {
        try {
            $parsedDoc = $runRes['Stdout'] | ConvertFrom-Json
        } catch {
            Write-Diag ('FAIL: unable to parse JSON output from fibtitan campaign (' + $tr['Name'] + '): ' + $_.Exception.Message)
            $overallStatus = 'FAIL'
            $stopReason = 'invalid JSON from fibtitan campaign'
            $finalExitCode = if ($runRes['ExitCode'] -ne 0) { $runRes['ExitCode'] } else { $ExitRuntimeIO }
            break
        }
    }

    if ($null -ne $parsedDoc) {
        $sv = [string](Get-JsonProp -Obj $parsedDoc -Name 'schema_version' -Default '')
        if (-not [string]::IsNullOrWhiteSpace($sv)) {
            $firstSchema = $sv
        }
        $sa = [string](Get-JsonProp -Obj $parsedDoc -Name 'started_at' -Default '')
        if ($tIdx -eq 0 -and -not [string]::IsNullOrWhiteSpace($sa)) {
            $firstStarted = $sa
        }
        $docSteps = @(Get-JsonProp -Obj $parsedDoc -Name 'steps' -Default @())
        foreach ($st in $docSteps) {
            [void]$mergedSteps.Add($st)
            $cumWriteBytes = $cumWriteBytes + (Parse-UInt64Field (Get-JsonProp -Obj $st -Name 'total_write_bytes' -Default '0'))
        }
    }

    if ($runRes['ExitCode'] -ne 0) {
        $overallStatus = 'FAIL'
        $docStatus = [string](Get-JsonProp -Obj $parsedDoc -Name 'overall_status' -Default 'FAIL')
        $stopReason = ('fibtitan campaign tranche {0} exited {1} (status={2})' -f $tr['Name'], $runRes['ExitCode'], $docStatus)
        $finalExitCode = $runRes['ExitCode']
        break
    }

    # Inter-tranche gate for Profile A after <= 1T tranche before escalating to 1.5T+.
    if (-not $DryRun -and $tIdx -lt ($tranches.Count - 1)) {
        if ($ReclaimWaitSec -gt 0) {
            Start-Sleep -Seconds $ReclaimWaitSec
        }
        $midAfter = Get-FilePhysicalBytes -Path $resolvedVhdx
        $midRatio = Compute-ReclaimRatio -BeforeBytes $vhdxBefore -PeakBytes $vhdxPeak -AfterBytes $midAfter
        if ($vhdxPeak -gt $vhdxBefore -and $midRatio -lt $MinReclaimRatio) {
            $overallStatus = 'FAIL'
            $stopReason = ('VHDX reclaim_ratio after {0} is {1} < {2}; blocking escalation to 1.5T+' -f $tr['Name'], (Format-InvDouble -Value $midRatio -Decimals 4), (Format-InvDouble -Value $MinReclaimRatio -Decimals 2))
            Write-Diag ('FAIL: ' + $stopReason)
            $finalExitCode = $ExitRuntimeIO
            break
        }
        if ($smartBefore['Available']) {
            $smartMid = Read-SmartNvmeWrittenGiB -Device $smartBefore['Device']
            if ($smartMid['Available']) {
                $smartAfter = $smartMid
                $smartDelta = $smartMid['WrittenGiB'] - $smartBefore['WrittenGiB']
                if ($smartDelta -gt [double]$MaxTbwGib) {
                    $overallStatus = 'FAIL'
                    $stopReason = ('SMART NVMe delta writes ({0} GiB) exceeded max_tbw_gib ({1} GiB) before {2}' -f (Format-InvDouble -Value $smartDelta -Decimals 2), $MaxTbwGib.ToString($Inv), $tranches[$tIdx + 1]['Name'])
                    Write-Diag ('FAIL: ' + $stopReason)
                    $finalExitCode = $ExitRuntimeIO
                    break
                }
            }
        }
    }
}

# 6. Post-run VHDX physical size (t + 5 s) and SMART NVMe delta check.
if (-not $DryRun -and $ReclaimWaitSec -gt 0) {
    Start-Sleep -Seconds $ReclaimWaitSec
}
$vhdxAfter = Get-FilePhysicalBytes -Path $resolvedVhdx
if ($vhdxAfter -gt $vhdxPeak) {
    $vhdxPeak = $vhdxAfter
}
$reclaimRatio = Compute-ReclaimRatio -BeforeBytes $vhdxBefore -PeakBytes $vhdxPeak -AfterBytes $vhdxAfter

if (-not $DryRun -and $finalExitCode -eq $ExitOK -and $vhdxPeak -gt $vhdxBefore -and $reclaimRatio -lt $MinReclaimRatio) {
    $overallStatus = 'FAIL'
    $stopReason = ('final VHDX reclaim_ratio is {0} < {1}' -f (Format-InvDouble -Value $reclaimRatio -Decimals 4), (Format-InvDouble -Value $MinReclaimRatio -Decimals 2))
    Write-Diag ('FAIL: ' + $stopReason)
    $finalExitCode = $ExitRuntimeIO
}

if ($smartBefore['Available']) {
    $smartEnd = Read-SmartNvmeWrittenGiB -Device $smartBefore['Device']
    if ($smartEnd['Available']) {
        $smartAfter = $smartEnd
        $smartDeltaEnd = $smartAfter['WrittenGiB'] - $smartBefore['WrittenGiB']
        if (-not $DryRun -and $finalExitCode -eq $ExitOK -and $smartDeltaEnd -gt [double]$MaxTbwGib) {
            $overallStatus = 'FAIL'
            $stopReason = ('final SMART NVMe delta writes ({0} GiB) exceeded max_tbw_gib ({1} GiB)' -f (Format-InvDouble -Value $smartDeltaEnd -Decimals 2), $MaxTbwGib.ToString($Inv))
            Write-Diag ('FAIL: ' + $stopReason)
            $finalExitCode = $ExitRuntimeIO
        }
    }
}

# 7. Merge host_telemetry into fibtitan-campaign-v1 report and emit outputs.
$hostTelemetry = [ordered]@{
    sparse_vhdx_ok           = [bool]$sparseCheck['IsSparse']
    vhdx_phys_before_bytes   = $vhdxBefore.ToString($Inv)
    vhdx_phys_peak_bytes     = $vhdxPeak.ToString($Inv)
    vhdx_phys_after_bytes    = $vhdxAfter.ToString($Inv)
    vhdx_reclaim_ratio       = [double]$reclaimRatio
    smart_available          = [bool]$smartBefore['Available']
    smart_written_before_gib = [double]$smartBefore['WrittenGiB']
    smart_written_after_gib  = [double]$smartAfter['WrittenGiB']
    max_tbw_gib              = [double]$MaxTbwGib
}

$finalReport = [ordered]@{
    schema_version = $firstSchema
    profile        = $Profile
    dry_run        = [bool]$DryRun
    started_at     = $firstStarted
    local_cu_cost  = 0
    host_telemetry = $hostTelemetry
    steps          = @($mergedSteps.ToArray())
    overall_status = $overallStatus
}
if (-not [string]::IsNullOrWhiteSpace($stopReason)) {
    $finalReport['stop_reason'] = $stopReason
}

$jsonText = ($finalReport | ConvertTo-Json -Depth 10).Replace("`r`n", "`n")
$mdText = Format-CampaignMarkdown -Report $finalReport

if (-not [string]::IsNullOrWhiteSpace($OutDir)) {
    $outDirFull = [System.IO.Path]::GetFullPath($OutDir)
    $jsonOutPath = Join-Path $outDirFull 'campaign_report.json'
    $mdOutPath = Join-Path $outDirFull 'campaign_report.md'
    Write-Utf8LfAtomic -Path $jsonOutPath -Content $jsonText
    Write-Utf8LfAtomic -Path $mdOutPath -Content $mdText
}

Write-Output $jsonText
exit $finalExitCode
