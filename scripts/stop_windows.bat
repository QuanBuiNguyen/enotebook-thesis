@echo off
setlocal

if "%ASR_PORT%"=="" set "ASR_PORT=2001"
if "%BACKEND_PORT%"=="" set "BACKEND_PORT=8080"

echo.
echo ============================================================
echo  E-Notebook local stop ^(Windows^)
echo ============================================================
echo  Stopping processes on ports %ASR_PORT% and %BACKEND_PORT%
echo.

call :kill_port %ASR_PORT%
call :kill_port %BACKEND_PORT%

echo.
echo [OK] Done.
pause
exit /b 0

:kill_port
set "PORT=%~1"
for /f "tokens=5" %%P in ('netstat -ano ^| findstr /R /C:":%PORT% .*LISTENING"') do (
  echo [INFO] Killing PID %%P on port %PORT%
  taskkill /PID %%P /F >nul 2>nul
)
exit /b 0
