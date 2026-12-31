@echo off
rem codeviz from Windows: runs the tool inside WSL. Windows paths like D:\x\y.c are fine.
setlocal
set "ARGS=%*"
if defined ARGS set "ARGS=%ARGS:\=/%"
wsl -d Ubuntu-24.04 -- python3 -I /mnt/d/codeviz/codeviz.py %ARGS%
