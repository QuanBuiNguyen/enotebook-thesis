@echo off
setlocal

powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0start_windows.ps1" %*

if errorlevel 1 (
  echo.
  echo [ERROR] Local launcher failed. See logs\local_asr_stderr.log and logs\local_backend_stderr.log
  pause
  exit /b 1
)

echo.
echo [OK] Local services are ready.
echo Backend: http://localhost:8080
echo ASR:     http://localhost:2001
echo Logs:    logs\local_asr_stdout.log, logs\local_backend_stdout.log
echo.
echo Press any key to close this launcher window. Services will keep running.
pause >nul

endlocal
