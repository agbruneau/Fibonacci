# bootstrap.ps1 - Idempotent out-of-repo installer for pinned Z3 and tla2tools.jar.
# Targets Windows PowerShell 5.1+ (pure 7-bit ASCII, LF, Set-StrictMode).

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$FormalDir = Split-Path -Parent $ScriptDir
$ToolsEnvPath = Join-Path $FormalDir 'tools.env'

if (-not (Test-Path $ToolsEnvPath)) {
    throw "Missing formal/tools.env at $ToolsEnvPath"
}

$ToolsEnv = @{}
foreach ($line in [System.IO.File]::ReadAllLines($ToolsEnvPath)) {
    $trimmed = $line.Trim()
    if ([string]::IsNullOrEmpty($trimmed) -or $trimmed.StartsWith('#')) {
        continue
    }
    if ($trimmed -match '^([A-Z0-9_]+)=(.+)$') {
        $ToolsEnv[$Matches[1]] = $Matches[2].Trim()
    }
}

foreach ($req in @('Z3_VERSION', 'Z3_WIN_URL', 'Z3_WIN_SHA256', 'Z3_WIN_BIN_SHA256', 'TLA2TOOLS_VERSION', 'TLA2TOOLS_URL', 'TLA2TOOLS_SHA256')) {
    if (-not $ToolsEnv.ContainsKey($req) -or [string]::IsNullOrWhiteSpace($ToolsEnv[$req])) {
        throw "formal/tools.env missing required key $req"
    }
}

function Invoke-CapturedProcess {
    param(
        [string]$FileName,
        [string]$Arguments
    )
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $FileName
    $psi.Arguments = $Arguments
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

function Get-Sha256Lower {
    param([string]$FilePath)
    return (Get-FileHash -Algorithm SHA256 -Path $FilePath).Hash.ToLower([System.Globalization.CultureInfo]::InvariantCulture)
}

function Assert-Java21 {
    $javaCmd = Get-Command java -ErrorAction SilentlyContinue
    if ($null -eq $javaCmd) {
        throw 'java not found on PATH; OpenJDK 21+ is required for tla2tools.jar'
    }
    $res = Invoke-CapturedProcess -FileName $javaCmd.Source -Arguments '-version'
    $combined = ($res.StdOut + "`n" + $res.StdErr).Trim()
    if ($res.ExitCode -ne 0) {
        throw "java -version failed (exit $($res.ExitCode)): $combined"
    }
    if ($combined -match 'version\s+"(\d+)(?:\.(\d+))?') {
        $major = [int]::Parse($Matches[1], [System.Globalization.CultureInfo]::InvariantCulture)
        if ($major -lt 21) {
            throw "OpenJDK 21+ required, found Java $major ($combined)"
        }
        Write-Host ("Java OK: " + ($combined -split "`n")[0].Trim())
    } else {
        throw "Unable to parse java -version output: $combined"
    }
}

Assert-Java21

if ([string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
    throw 'LOCALAPPDATA environment variable is not set'
}

$CacheRoot = Join-Path $env:LOCALAPPDATA 'fib-formal-tools'
New-Item -ItemType Directory -Force -Path $CacheRoot | Out-Null

# Ensure TLS 1.2+ on Windows PowerShell 5.1.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

# 1. Install/verify tla2tools.jar
$TlaJarPath = Join-Path $CacheRoot 'tla2tools.jar'
$WantTlaHash = $ToolsEnv['TLA2TOOLS_SHA256'].ToLower([System.Globalization.CultureInfo]::InvariantCulture)
$NeedTla = $true
if (Test-Path $TlaJarPath) {
    $curTlaHash = Get-Sha256Lower -FilePath $TlaJarPath
    if ($curTlaHash -eq $WantTlaHash) {
        $NeedTla = $false
        Write-Host "tla2tools.jar $($ToolsEnv['TLA2TOOLS_VERSION']) cached and SHA-256 verified."
    }
}
if ($NeedTla) {
    $tmpJar = Join-Path $CacheRoot ('tla2tools.jar.tmp.' + [System.Guid]::NewGuid().ToString('N'))
    Write-Host "Downloading tla2tools.jar $($ToolsEnv['TLA2TOOLS_VERSION'])..."
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $ToolsEnv['TLA2TOOLS_URL'] -OutFile $tmpJar
        $gotHash = Get-Sha256Lower -FilePath $tmpJar
        if ($gotHash -ne $WantTlaHash) {
            throw "SHA-256 mismatch for tla2tools.jar: got $gotHash, want $WantTlaHash"
        }
        if (Test-Path $TlaJarPath) {
            Remove-Item -Force -Path $TlaJarPath
        }
        Move-Item -Force -Path $tmpJar -Destination $TlaJarPath
        Write-Host "tla2tools.jar $($ToolsEnv['TLA2TOOLS_VERSION']) installed and verified."
    } finally {
        if (Test-Path $tmpJar) {
            Remove-Item -Force -Path $tmpJar -ErrorAction SilentlyContinue
        }
    }
}

# 2. Install/verify Z3
$Z3Dir = Join-Path $CacheRoot 'z3'
$Z3ExePath = Join-Path $Z3Dir 'bin\z3.exe'
$Z3StampPath = Join-Path $Z3Dir '.archive.sha256'
$WantZ3Hash = $ToolsEnv['Z3_WIN_SHA256'].ToLower([System.Globalization.CultureInfo]::InvariantCulture)
$WantZ3BinHash = $ToolsEnv['Z3_WIN_BIN_SHA256'].ToLower([System.Globalization.CultureInfo]::InvariantCulture)
$Utf8NoBom = New-Object System.Text.UTF8Encoding($false)

$NeedZ3 = $true
if ((Test-Path $Z3ExePath) -and (Test-Path $Z3StampPath)) {
    $curStamp = [System.IO.File]::ReadAllText($Z3StampPath, $Utf8NoBom).Trim().ToLower([System.Globalization.CultureInfo]::InvariantCulture)
    $curBinHash = Get-Sha256Lower -FilePath $Z3ExePath
    if (($curStamp -eq $WantZ3Hash) -and ($curBinHash -eq $WantZ3BinHash)) {
        $NeedZ3 = $false
        Write-Host "Z3 $($ToolsEnv['Z3_VERSION']) cached and SHA-256 verified."
    }
}
if ($NeedZ3) {
    $workId = [System.Guid]::NewGuid().ToString('N')
    $tmpZip = Join-Path $CacheRoot ("z3.$workId.zip")
    $tmpExtract = Join-Path $CacheRoot ("z3.extract.$workId")
    Write-Host "Downloading Z3 $($ToolsEnv['Z3_VERSION'])..."
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $ToolsEnv['Z3_WIN_URL'] -OutFile $tmpZip
        $gotHash = Get-Sha256Lower -FilePath $tmpZip
        if ($gotHash -ne $WantZ3Hash) {
            throw "SHA-256 mismatch for z3 archive: got $gotHash, want $WantZ3Hash"
        }
        Expand-Archive -Path $tmpZip -DestinationPath $tmpExtract -Force
        $foundExe = Get-ChildItem -Path $tmpExtract -Recurse -Filter 'z3.exe' | Select-Object -First 1
        if ($null -eq $foundExe) {
            throw 'Downloaded Z3 archive does not contain z3.exe'
        }
        $binDir = Split-Path -Parent $foundExe.FullName
        $extractedRoot = Split-Path -Parent $binDir
        if (Test-Path $Z3Dir) {
            Remove-Item -Recurse -Force -Path $Z3Dir
        }
        Move-Item -Force -Path $extractedRoot -Destination $Z3Dir
        $gotBinHash = Get-Sha256Lower -FilePath $Z3ExePath
        if ($gotBinHash -ne $WantZ3BinHash) {
            throw "SHA-256 mismatch for extracted z3.exe: got $gotBinHash, want $WantZ3BinHash"
        }
        [System.IO.File]::WriteAllText($Z3StampPath, $WantZ3Hash + "`n", $Utf8NoBom)
        Write-Host "Z3 $($ToolsEnv['Z3_VERSION']) installed and verified."
    } finally {
        if (Test-Path $tmpZip) {
            Remove-Item -Force -Path $tmpZip -ErrorAction SilentlyContinue
        }
        if (Test-Path $tmpExtract) {
            Remove-Item -Recurse -Force -Path $tmpExtract -ErrorAction SilentlyContinue
        }
    }
}

# 3. Smoke check both tools
$z3Check = Invoke-CapturedProcess -FileName $Z3ExePath -Arguments '--version'
if ($z3Check.ExitCode -ne 0) {
    throw "z3.exe --version failed (exit $($z3Check.ExitCode)): $($z3Check.StdErr)"
}
Write-Host ("Z3 check: " + $z3Check.StdOut.Trim())

$tlcCheck = Invoke-CapturedProcess -FileName 'java' -Arguments ('-cp "' + $TlaJarPath + '" tlc2.TLC -h')
$tlcOut = ($tlcCheck.StdOut + "`n" + $tlcCheck.StdErr).Trim()
if ((($tlcCheck.ExitCode -ne 0) -and ($tlcCheck.ExitCode -ne 1)) -or ($tlcOut -notmatch 'TLC - provides model checking')) {
    throw "tlc2.TLC -h failed (exit $($tlcCheck.ExitCode)): $tlcOut"
}
Write-Host ('TLC check: ' + (($tlcOut -split "`n" | Where-Object { $_ -match 'TLC - ' } | Select-Object -First 1).Trim()))
