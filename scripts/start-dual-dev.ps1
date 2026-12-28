param(
    [string]$NameA = '开发端 A',
    [string]$NameB = '开发端 B',
    [switch]$NoBuild,
    [switch]$KeepData,
    [switch]$StopExisting,
    [switch]$StopOnly
)

$ErrorActionPreference = 'Stop'
$env:GOWORK = 'off'
$project = Split-Path -Parent $PSScriptRoot
$runtimeRoot = Join-Path $project '.runtime\dual-dev'
$binDir = Join-Path $runtimeRoot 'bin'
$exe = Join-Path $binDir 'GoIM.exe'

function Quote-WindowsArgument([string]$Value) {
    $escaped = [regex]::Replace($Value, '(\\*)"', '$1$1\"')
    return '"' + [regex]::Replace($escaped, '(\\+)$', '$1$1') + '"'
}

if ($StopExisting -or $StopOnly) {
    Get-Process -Name GoIM -ErrorAction SilentlyContinue |
        Where-Object { $_.Path -like (Join-Path $runtimeRoot '*') } |
        Stop-Process -Force
    Start-Sleep -Milliseconds 300
    if ($StopOnly) {
        Write-Host 'Stopped existing dual-dev GoIM instances.'
        return
    }
}

New-Item -ItemType Directory -Path $binDir -Force | Out-Null

if (!$NoBuild -or !(Test-Path -LiteralPath $exe -PathType Leaf)) {
    Write-Host "Building GoIM dev binary -> $exe"
    Push-Location $project
    try {
        go build -trimpath -o $exe ./cmd/goim
        if ($LASTEXITCODE -ne 0) {
            throw "go build ./cmd/goim failed (exit $LASTEXITCODE)"
        }
    } finally {
        Pop-Location
    }
}

if ($KeepData) {
    $runDir = Join-Path $runtimeRoot 'persist'
} else {
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $runDir = Join-Path $runtimeRoot "$stamp-$([guid]::NewGuid().ToString('N').Substring(0, 6))"
}
New-Item -ItemType Directory -Path $runDir -Force | Out-Null

$started = [System.Collections.Generic.List[System.Diagnostics.Process]]::new()

function Start-DevClient([string]$Folder, [string]$ClientName, [string]$Connect = '') {
    $clientDir = Join-Path $runDir $Folder
    $dataDir = Join-Path $clientDir 'data'
    $downloadDir = Join-Path $clientDir 'downloads'
    $stdoutLog = Join-Path $clientDir 'stdout.log'
    $stderrLog = Join-Path $clientDir 'stderr.log'
    New-Item -ItemType Directory -Path $dataDir, $downloadDir -Force | Out-Null

    $arguments = @(
        '--data-dir', $dataDir,
        '--download-dir', $downloadDir,
        '--listen', '127.0.0.1:0',
        '--name', $ClientName,
        '--no-discovery',
        '--no-compatibility'
    )
    if ($Connect) {
        $arguments += @('--connect', $Connect)
    }

    $commandLine = ($arguments | ForEach-Object { Quote-WindowsArgument $_ }) -join ' '
    $proc = Start-Process -FilePath $exe -WorkingDirectory $project -ArgumentList $commandLine -PassThru `
        -RedirectStandardOutput $stdoutLog -RedirectStandardError $stderrLog
    $started.Add($proc)

    $deadline = [Diagnostics.Stopwatch]::StartNew()
    do {
        $proc.Refresh()
        if ($proc.HasExited) {
            throw "$ClientName exited early (code $($proc.ExitCode)). See: $stderrLog"
        }
        if ($proc.MainWindowHandle -ne [IntPtr]::Zero) { break }
        Start-Sleep -Milliseconds 100
    } while ($deadline.Elapsed.TotalSeconds -lt 15)

    if ($proc.MainWindowHandle -eq [IntPtr]::Zero) {
        throw "$ClientName did not open its main window within 15s. See: $stderrLog"
    }

    $activationPath = Join-Path $dataDir '.goim-activation.json'
    $activationPort = $null
    if (Test-Path -LiteralPath $activationPath) {
        $activation = Get-Content -Raw -LiteralPath $activationPath | ConvertFrom-Json
        if ($activation.PID -eq $proc.Id) { $activationPort = [int]$activation.Port }
    }

    $listener = $null
    $portDeadline = [Diagnostics.Stopwatch]::StartNew()
    while (!$listener -and $portDeadline.Elapsed.TotalSeconds -lt 5) {
        $listener = Get-NetTCPConnection -State Listen -OwningProcess $proc.Id -LocalAddress '127.0.0.1' -ErrorAction SilentlyContinue |
            Where-Object { $_.LocalPort -notin 2425, 9013, $activationPort } |
            Select-Object -First 1
        if (!$listener) { Start-Sleep -Milliseconds 100 }
    }
    if (!$listener) {
        throw "$ClientName did not expose a loopback GoIM TCP port."
    }

    $endpoint = "127.0.0.1:$($listener.LocalPort)"
    Write-Host "Started [$ClientName]  PID=$($proc.Id)  Listen=$endpoint"
    Write-Host "  Data:   $dataDir"
    Write-Host "  Stderr: $stderrLog"
    return $endpoint
}

try {
    $addrA = Start-DevClient 'client-a' $NameA
    $addrB = Start-DevClient 'client-b' $NameB $addrA
    Write-Host ''
    Write-Host "Dual dev clients are connected ($NameA <-> $NameB)."
    Write-Host "Stop both: powershell -ExecutionPolicy Bypass -File `"$PSCommandPath`" -StopOnly"
} catch {
    foreach ($p in $started) {
        if (!$p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
    }
    throw
} finally {
    foreach ($p in $started) { $p.Dispose() }
}
