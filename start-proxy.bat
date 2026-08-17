@echo off
REM start-proxy.bat
REM Starts ollama-context-monitor in proxy mode on Windows.
REM
REM Usage:
REM   start-proxy.bat
REM   set PROXY_PORT=8080 && start-proxy.bat
REM   set DEFAULT_CONTEXT_LENGTH=8192 && start-proxy.bat
REM   set OLLAMA_MONITOR_AUTH_TOKEN=my-token && start-proxy.bat

setlocal

if "%PROXY_PORT%"=="" set PROXY_PORT=9090
if "%DASH_PORT%"=="" set DASH_PORT=9091
if "%UPSTREAM%"=="" set UPSTREAM=http://localhost:11434
if "%DEFAULT_CONTEXT_LENGTH%"=="" set DEFAULT_CONTEXT_LENGTH=4096
set BIN=ollama-context-monitor.exe

REM Verify Ollama responds on upstream
curl -sf "%UPSTREAM%/api/tags" >nul 2>&1
if errorlevel 1 (
    echo [!] Could not contact Ollama at %UPSTREAM%
    echo     Make sure Ollama is running: ollama serve
    exit /b 1
)

REM Compile if binary does not exist
if not exist "%BIN%" (
    echo [*] Building %BIN%...
    go build -o "%BIN%" . -ldflags "-H=windowsgui"
    if errorlevel 1 (
        echo [!] Build error. Verify that Go is installed.
        exit /b 1
    )
)

echo ==========================================
echo   OLLAMA CONTEXT MONITOR - PROXY MODE
echo ==========================================
echo   Proxy:     http://127.0.0.1:%PROXY_PORT%
echo   Upstream:  %UPSTREAM%
echo   Dashboard: http://127.0.0.1:%DASH_PORT%
echo ==========================================
echo.
echo Point your clients to http://127.0.0.1:%PROXY_PORT%
echo The authentication token will be shown on startup.
echo.
echo Examples:
echo   curl -H "Authorization: Bearer ^<TOKEN^>" http://127.0.0.1:%PROXY_PORT%/api/generate -d "{\"model\":\"llama3.2\",\"prompt\":\"hello\"}"
echo   set OLLAMA_HOST=http://127.0.0.1:%PROXY_PORT% ollama run llama3.2
echo.

set AUTH_ARGS=
if not "%OLLAMA_MONITOR_AUTH_TOKEN%"=="" set AUTH_ARGS=--auth-token %OLLAMA_MONITOR_AUTH_TOKEN%

"%BIN%" --bind "127.0.0.1:%PROXY_PORT%" --upstream "%UPSTREAM%" --dashboard "127.0.0.1:%DASH_PORT%" --default-context-length "%DEFAULT_CONTEXT_LENGTH%" %AUTH_ARGS%
