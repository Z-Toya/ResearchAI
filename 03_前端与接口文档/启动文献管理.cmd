@echo off
cd /d "%~dp0"
".runtime\tools\node\node.exe" "scripts\start-papers.cjs"
if errorlevel 1 pause
