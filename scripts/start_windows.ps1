param(
    [int]$AsrPort = $(if ($env:ASR_PORT) { [int]$env:ASR_PORT } else { 2001 }),
    [int]$BackendPort = $(if ($env:BACKEND_PORT) { [int]$env:BACKEND_PORT } else { 8080 }),
    [string]$Language = $(if ($env:LANGUAGE) { $env:LANGUAGE } else { "vi" }),
    [string]$Device = $(if ($env:DEVICE) { $env:DEVICE } else { "cpu" }),
    [double]$MinChunkSize = $(if ($env:MIN_CHUNK_SIZE) { [double]$env:MIN_CHUNK_SIZE } else { 2.0 }),
    [double]$VadThreshold = $(if ($env:VAD_THRESHOLD) { [double]$env:VAD_THRESHOLD } else { 0.25 }),
    [double]$ChunkSize = $(if ($env:CHUNK_SIZE) { [double]$env:CHUNK_SIZE } else { 25.0 }),
    [int]$WaitSeconds = 180,
    [switch]$NoBrowser
)

$ErrorActionPreference = "Stop"

$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
$LogsDir = Join-Path $Root "logs"
$AsrOut = Join-Path $LogsDir "local_asr_stdout.log"
$AsrErr = Join-Path $LogsDir "local_asr_stderr.log"
$BackendOut = Join-Path $LogsDir "local_backend_stdout.log"
$BackendErr = Join-Path $LogsDir "local_backend_stderr.log"

function Write-Step($Message) {
    Write-Host "[INFO] $Message" -ForegroundColor Cyan
}

function Write-Ok($Message) {
    Write-Host "[OK] $Message" -ForegroundColor Green
}

function Write-Warn($Message) {
    Write-Host "[WARN] $Message" -ForegroundColor Yellow
}

function Test-Http($Url, $TimeoutSec = 2) {
    try {
        Invoke-RestMethod -Uri $Url -TimeoutSec $TimeoutSec | Out-Null
        return $true
    } catch {
        return $false
    }
}

function Wait-Http($Name, $Url, $TimeoutSeconds, $LogPath) {
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline) {
        if (Test-Http $Url 3) {
            Write-Ok "$Name is ready: $Url"
            return $true
        }
        Start-Sleep -Seconds 3
    }

    Write-Warn "$Name did not become ready within ${TimeoutSeconds}s"
    if (Test-Path $LogPath) {
        Write-Host "---- $Name log tail: $LogPath ----" -ForegroundColor DarkGray
        Get-Content $LogPath -Tail 80
    }
    return $false
}

function Stop-Port($Port) {
    $listeners = @(Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue)
    foreach ($listener in $listeners) {
        if ($listener.OwningProcess -and $listener.OwningProcess -ne $PID) {
            Write-Warn "Stopping existing PID $($listener.OwningProcess) on port $Port"
            Stop-Process -Id $listener.OwningProcess -Force -ErrorAction SilentlyContinue
        }
    }
}

Write-Host ""
Write-Host "============================================================"
Write-Host " E-Notebook local launcher (Windows, no Docker)"
Write-Host "============================================================"
Write-Host " Root        : $Root"
Write-Host " Backend URL : http://localhost:$BackendPort"
Write-Host " ASR URL     : http://localhost:$AsrPort"
Write-Host " ASR device  : $Device"
Write-Host " Logs        : $LogsDir"
Write-Host ""

New-Item -ItemType Directory -Force $LogsDir | Out-Null

$Python = Join-Path $Root ".venv\Scripts\python.exe"
if (!(Test-Path $Python)) {
    throw "Missing Python venv at $Python. Run: python -m venv .venv; .venv\Scripts\python.exe -m pip install -r requirements.txt"
}

$BackendEnv = Join-Path $Root "backend\.env"
$BackendEnvExample = Join-Path $Root "backend\.env.example"
if (!(Test-Path $BackendEnv) -and (Test-Path $BackendEnvExample)) {
    Write-Step "Creating backend\.env from backend\.env.example"
    Copy-Item $BackendEnvExample $BackendEnv
}

$Go = Get-Command go -ErrorAction SilentlyContinue
$BackendExe = Join-Path $Root "backend\server.exe"
if ($Go) {
    $BackendFile = $Go.Source
    $BackendArgs = @("run", "cmd/main.go")
} elseif (Test-Path $BackendExe) {
    $BackendFile = $BackendExe
    $BackendArgs = @()
} else {
    throw "Go is not in PATH and backend\server.exe does not exist. Build once with: cd backend; go build -o server.exe ./cmd/main.go"
}

Stop-Port $AsrPort
Stop-Port $BackendPort
Start-Sleep -Seconds 1

Remove-Item -Force $AsrOut, $AsrErr, $BackendOut, $BackendErr -ErrorAction SilentlyContinue

Write-Step "Starting Python ASR"
$AsrArgs = @(
    "-m", "server.cohere_server",
    "--host", "0.0.0.0",
    "--port", "$AsrPort",
    "--language", $Language,
    "--device", $Device,
    "--min-chunk-size", "$MinChunkSize",
    "--vad-threshold", "$VadThreshold",
    "--chunk-size", "$ChunkSize",
    "--use-vad-chunking",
    "--use-dedup",
    "--use-diarization"
)
$asrProcess = Start-Process -FilePath $Python -ArgumentList $AsrArgs -WorkingDirectory $Root -RedirectStandardOutput $AsrOut -RedirectStandardError $AsrErr -PassThru -WindowStyle Hidden
Write-Step "Python ASR PID: $($asrProcess.Id)"

Write-Step "Starting Go backend"
$backendEnvVars = @{
    "PORT" = "$BackendPort"
    "STT_SERVICE_URL" = "http://localhost:$AsrPort"
}
$previousEnv = @{}
foreach ($key in $backendEnvVars.Keys) {
    $previousEnv[$key] = [Environment]::GetEnvironmentVariable($key, "Process")
    [Environment]::SetEnvironmentVariable($key, $backendEnvVars[$key], "Process")
}
try {
    $backendProcess = Start-Process -FilePath $BackendFile -ArgumentList $BackendArgs -WorkingDirectory (Join-Path $Root "backend") -RedirectStandardOutput $BackendOut -RedirectStandardError $BackendErr -PassThru -WindowStyle Hidden
} finally {
    foreach ($key in $previousEnv.Keys) {
        [Environment]::SetEnvironmentVariable($key, $previousEnv[$key], "Process")
    }
}
Write-Step "Go backend PID: $($backendProcess.Id)"

$backendReady = Wait-Http "Go backend" "http://localhost:$BackendPort/health" 45 $BackendErr
$asrReady = Wait-Http "Python ASR" "http://localhost:$AsrPort/health" $WaitSeconds $AsrErr

Write-Host ""
if ($backendReady -and $asrReady) {
    Write-Ok "All services are ready."
    Write-Host "Open: http://localhost:$BackendPort"
    if (!$NoBrowser) {
        Start-Process "http://localhost:$BackendPort"
    }
} else {
    Write-Warn "One or more services failed readiness checks."
    Write-Host "Logs:"
    Write-Host "  $AsrErr"
    Write-Host "  $BackendErr"
    exit 1
}
