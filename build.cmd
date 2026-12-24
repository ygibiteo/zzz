@echo off
rem build.cmd, at the root of the zzz repo: builds zzz.exe from source.
rem The administrator manifest and icon come from cmd\zzz\rsrc_windows_amd64.syso.
setlocal
cd /d "%~dp0"
where go >nul 2>nul
if errorlevel 1 (
  echo Go is not installed. It is free, from go.dev, about 70 MB.
  choice /m "Install it now with winget"
  if errorlevel 2 exit /b 1
  winget install --id GoLang.Go -e || exit /b 1
  echo Close this window and run build.cmd again so the new PATH is picked up.
  exit /b 0
)
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H windowsgui" -o zzz.exe ./cmd/zzz || exit /b 1
echo.
echo Built %CD%\zzz.exe
