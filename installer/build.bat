@echo off
rem Builds bin\RadginSetup.exe (installer + uninstaller) from the current source.
cd /d "%~dp0.."
go build -trimpath -ldflags "-s -w -H windowsgui" -o bin\radgin.exe .\app || exit /b 1
if not exist installer\payload mkdir installer\payload
copy /y bin\radgin.exe installer\payload\radgin.exe >nul
copy /y app\logo128.png installer\payload\logo128.png >nul
copy /y app\rsrc_windows_amd64.syso installer\rsrc_windows_amd64.syso >nul
for /f "tokens=2 delims==" %%v in ('findstr /c:"const appVersion" app\version.go') do set V=%%~v
set V=%V: =%
set V=%V:"=%
powershell -NoProfile -ExecutionPolicy Bypass -File installer\shellext\build.ps1 -Version %V% || exit /b 1
go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=%V%" -o bin\RadginSetup.exe .\installer || exit /b 1
echo built bin\RadginSetup.exe (v%V%)
