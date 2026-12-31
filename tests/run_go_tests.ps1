# All checks for the Go program. Prints ALL GREEN and exits 0 only if everything passes.
#   powershell -ExecutionPolicy Bypass -File D:\codeviz\tests\run_go_tests.ps1
$ErrorActionPreference = 'Continue'
$root = Split-Path $PSScriptRoot
$cli = "$root\codeviz-cli.exe"
$fail = 0
function Ok($m) { "  ok    $m" }
function Bad($m) { "  FAIL  $m"; $script:fail = 1 }

"1. build, vet and unit tests"
$o = powershell -NoProfile -ExecutionPolicy Bypass -File "$root\build.ps1" 2>&1
if ($LASTEXITCODE -eq 0) { Ok "built: $(($o | Select-String 'MB') -join '; ')" } else { Bad 'build'; $o }

"2. fails loudly"
$tmp = Join-Path $env:TEMP "codeviz_gotest"; Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue; New-Item -ItemType Directory $tmp | Out-Null
$env:CODEVIZ_OUT = "$tmp\out"
& $cli source "$tmp\nope.c" 2>$null | Out-Null; if ($LASTEXITCODE -eq 2) { Ok 'missing file -> exit 2' } else { Bad "missing file gave exit $LASTEXITCODE" }
'int f( { syntax error' | Set-Content -Encoding ascii "$tmp\broken.c"
& $cli source "$tmp\broken.c" 2>$null | Out-Null; if ($LASTEXITCODE -eq 1) { Ok 'compile error -> exit 1' } else { Bad "compile error gave exit $LASTEXITCODE" }
'#define X 1' | Set-Content -Encoding ascii "$tmp\empty.c"
& $cli source "$tmp\empty.c" 2>$null | Out-Null; if ($LASTEXITCODE -ne 0) { Ok 'no code -> non-zero' } else { Bad 'no code should fail' }
& $cli binary "$tmp\nope.exe" 2>$null | Out-Null; if ($LASTEXITCODE -eq 2) { Ok 'missing binary -> exit 2' } else { Bad "missing binary gave exit $LASTEXITCODE" }
& $cli frobnicate 2>$null | Out-Null; if ($LASTEXITCODE -eq 2) { Ok 'unknown command -> exit 2' } else { Bad 'unknown command' }
if (-not (Test-Path "$tmp\out\broken.c\index.html") -and -not (Test-Path "$tmp\out\empty.c\index.html")) { Ok 'no page written on failure' } else { Bad 'wrote a page despite failing' }
$net = Get-ChildItem 'C:\Windows\Microsoft.NET\Framework64\v4.0.30319\*.exe' -ErrorAction SilentlyContinue | Sort-Object Length | Select-Object -First 1 -Expand FullName
if ($net) { $o = & $cli binary $net 2>&1 | Out-String; if ($LASTEXITCODE -eq 2 -and $o -match '\.NET\s+program') { Ok 'a .NET program is refused at once, with the reason' } else { Bad ".NET: exit $LASTEXITCODE" } }
$o = & $cli binary "$root\README.md" 2>&1 | Out-String; if ($LASTEXITCODE -eq 2 -and $o -match 'not\s+a\s+kind\s+of\s+program') { Ok 'a file that is not a program -> a plain explanation' } else { Bad "not-a-program: exit $LASTEXITCODE $o" }
$mui = Get-ChildItem 'C:\Windows\System32\en-US\*.mui' -ErrorAction SilentlyContinue | Sort-Object Length | Select-Object -First 1 -Expand FullName
if ($mui) { $o = & $cli binary $mui 2>&1 | Out-String; if ($LASTEXITCODE -eq 1 -and $o -match 'found\s+no\s+code') { Ok 'a file with no code in it -> a plain explanation' } else { Bad "no-code file: exit $LASTEXITCODE $o" } }
$env:CODEVIZ_OUT = $null

"3. same answers as the Python reference"
$o = powershell -NoProfile -ExecutionPolicy Bypass -File "$root\tests\go_parity.ps1" -Exe $cli 2>&1
$o | Where-Object { $_ -match '^\s+(ok|FAIL)' -or $_ -match '^\s{8}' }
if ($LASTEXITCODE -ne 0) { $fail = 1 }

"4. HTTP API"
$o = python -I "$root\tests\api_tests.py" --exe $cli 2>&1
if ($LASTEXITCODE -eq 0) { Ok "$(($o | Select-String '  ok ').Count) API checks" } else { Bad 'API'; $o | Where-Object { $_ -notmatch '^codeviz:' } }

"5. packed programs"
$o = powershell -NoProfile -ExecutionPolicy Bypass -File "$root\tests\packer_tests.ps1" -Exe $cli 2>&1
$o | Where-Object { $_ -match '^\s+(ok|FAIL)' }
if ($LASTEXITCODE -ne 0) { $fail = 1 }

"6. installer (under a test name, in a temp folder: a real install is never touched)"
$setup = "$root\codeviz-setup.exe"; $d = Join-Path $env:TEMP 'codeviz_insttest'; $id = 'codeviz-selftest'
$key = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$id"; $lnk = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\$id.lnk"
if (Test-Path $setup) {
  Remove-Item -Recurse -Force $d -ErrorAction SilentlyContinue
  $p = Start-Process $setup -ArgumentList '/S', "/D=$d", "/ID=$id" -Wait -PassThru
  if ($p.ExitCode -eq 0 -and (Test-Path "$d\codeviz.exe") -and (Test-Path "$d\codeviz-cli.exe") -and (Test-Path "$d\uninstall.exe") -and (Test-Path "$d\MANUAL.md")) { Ok 'installs the programs, docs and uninstaller' } else { Bad 'install' }
  if ((Test-Path $lnk) -and (Test-Path $key)) { Ok 'Start menu shortcut and Installed-apps entry created' } else { Bad 'shortcut or registry entry missing' }
  $v = & "$d\codeviz-cli.exe" version; if ($v -match '^codeviz \d') { Ok "the installed copy runs ($v)" } else { Bad 'installed copy does not run' }
  $o = & "$d\codeviz-cli.exe" doctor | Out-String; if ($o -match 'Documents\\codeviz') { Ok 'installed copy keeps pages in Documents\codeviz' } else { Bad 'installed copy would keep pages in the program folder' }
  'mine' | Set-Content "$d\keep.txt"
  $p = Start-Process "$d\uninstall.exe" -ArgumentList '/S', "/ID=$id" -Wait -PassThru; Start-Sleep 5
  if ($p.ExitCode -eq 0 -and -not (Test-Path $lnk) -and -not (Test-Path $key) -and -not (Test-Path "$d\codeviz.exe") -and -not (Test-Path "$d\uninstall.exe")) { Ok 'uninstall removes everything it installed' } else { Bad 'uninstall left something behind' }
  if (Test-Path "$d\keep.txt") { Ok "uninstall leaves other files in the folder alone" } else { Bad 'uninstall deleted a file it did not install' }
  Remove-Item -Recurse -Force $d -ErrorAction SilentlyContinue
} else { '  skip  (codeviz-setup.exe not built)' }

Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
""
if ($fail) { "SOME TESTS FAILED"; exit 1 } else { "ALL GREEN" }
