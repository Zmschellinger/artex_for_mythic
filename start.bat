@echo off
rem Switch the console to UTF-8 so output renders correctly in any terminal.
chcp 65001 >nul 2>&1
rem ARTEX daemon start script (Windows)
rem
rem Usage:
rem   start.bat                  run in the foreground (stop with Ctrl-C)
rem   start.bat -addr :9000      extra args are passed through to artex
rem
rem This script does exactly one thing: it runs artex.exe, and when the
rem process exits it looks at the exit code and decides whether to start it
rem again.
rem
rem   0      user stopped it normally  -> exit the loop
rem   75     program requested restart -> run again immediately (someone
rem          clicked "one-click update" or "rollback" in the UI)
rem   other  abnormal exit             -> restart with backoff (1->2->4...max 60s)
rem
rem Download, SHA256 checksum verification, and version replacement are not
rem done here; artex handles all of it itself at startup (the selfupdate
rem package). The script stays simple. See the header of start.sh for details.

setlocal enabledelayedexpansion
cd /d "%~dp0"

set "BIN=artex.exe"
if not exist "%BIN%" (
	echo [artex] executable not found: %BIN% 1>&2
	exit /b 1
)

set "RESTART_CODE=75"
set "MAX_DELAY=60"
set /a delay=1

:loop
"%BIN%" %*
set "code=!ERRORLEVEL!"

if "!code!"=="0" (
	echo [artex] exited normally
	exit /b 0
)

if "!code!"=="%RESTART_CODE%" (
	rem Update/rollback is prepared. Running again lets artex finish the
	rem version swap at startup.
	echo [artex] restart requested: new version pending...
	set /a delay=1
	goto loop
)

echo [artex] abnormal exit ^(code=!code!^), restarting in !delay!s 1>&2
rem timeout fails on redirected consoles, so ping is used instead (an N-second
rem delay needs N+1 pings).
set /a pings=!delay!+1
ping -n !pings! 127.0.0.1 >nul 2>&1
set /a delay=!delay!*2
if !delay! gtr %MAX_DELAY% set /a delay=%MAX_DELAY%
goto loop
