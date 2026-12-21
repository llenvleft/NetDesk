@echo off
setlocal
cd /d "%~dp0"
set "GOOS=windows"
set "GOARCH=amd64"
set "CGO_ENABLED=0"
if not exist dist mkdir dist
go build -buildvcs=false -trimpath -ldflags="-H windowsgui -s -w" -o dist\NetDesk.exe .
if errorlevel 1 exit /b 1
echo Built dist\NetDesk.exe

