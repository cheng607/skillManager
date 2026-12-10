@echo off
rem Double-click entry for the PowerShell installer. Kept ASCII-only so the
rem console code page never mangles the path.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" %*
if errorlevel 1 pause
