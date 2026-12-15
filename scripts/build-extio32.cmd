@echo off
setlocal
set "VS="
for /f "usebackq tokens=*" %%i in (`"%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe" -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath`) do set "VS=%%i"
if not defined VS (
  echo Install Visual Studio C++ x86 build tools for the 32-bit ExtIO host.
  exit /b 1
)
call "%VS%\VC\Auxiliary\Build\vcvars32.bat" || exit /b 1
cl /nologo /std:c11 /O2 /MT /Fo:build8\host32.obj /Fe:build8\host32.exe decoders\extio\host.c user32.lib
