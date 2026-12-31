# Packed-program checks for codeviz. No real packer is needed: the samples are copies of a small Windows program
# with a section renamed to what a packer would leave behind, and the "unpacker" is a stand-in that just copies.
#   powershell -ExecutionPolicy Bypass -File D:\codeviz\tests\packer_tests.ps1 [-Exe path]
param([string]$Exe = "D:\codeviz\codeviz-cli.exe")
$fail = 0
function Ok($m) { "  ok    $m" }
function Bad($m) { "  FAIL  $m"; $script:fail = 1 }
$tmp = Join-Path $env:TEMP 'codeviz_packtest'; Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue; New-Item -ItemType Directory $tmp | Out-Null
$env:CODEVIZ_OUT = "$tmp\out"; $env:CODEVIZ_UPX = 'none'   # behave as if UPX were not installed

# make a copy of where.exe whose .text section carries a packer's name
function Fake($name, $section) {
  $b = [IO.File]::ReadAllBytes("$env:WINDIR\System32\where.exe")
  $find = [Text.Encoding]::ASCII.GetBytes('.text'); $at = -1
  for ($i = 0; $i -lt 2048 -and $at -lt 0; $i++) { $hit = $true; for ($j = 0; $j -lt 5; $j++) { if ($b[$i + $j] -ne $find[$j]) { $hit = $false; break } }; if ($hit) { $at = $i } }
  if ($at -lt 0) { throw 'could not find the .text section name' }
  $new = [Text.Encoding]::ASCII.GetBytes($section.PadRight(8, [char]0)); [Array]::Copy($new, 0, $b, $at, 8)
  [IO.File]::WriteAllBytes("$tmp\$name", $b); "$tmp\$name"
}
$upx = Fake 'packed_upx.exe' 'UPX0'
$vmp = Fake 'packed_vmp.exe' '.vmp0'

$sw = [Diagnostics.Stopwatch]::StartNew()
$o = & $Exe binary $upx 2>&1 | Out-String
if ($LASTEXITCODE -eq 2 -and $o -match 'packed\s+with\s+UPX' -and $o -match 'upx\.github\.io') { Ok "UPX-packed, no UPX tool -> says so and how to fix it ($([int]$sw.Elapsed.TotalSeconds)s, Ghidra not started)" } else { Bad "UPX without tool: exit $LASTEXITCODE $o" }
if ($sw.Elapsed.TotalSeconds -gt 30) { Bad 'detection should not involve Ghidra' }

$o = & $Exe binary $vmp 2>&1 | Out-String
if ($LASTEXITCODE -eq 2 -and $o -match 'protected\s+with\s+VMProtect' -and $o -match 'virtual\s+machine') { Ok 'VMProtect -> named, with why it cannot simply be reversed' } else { Bad "VMProtect: exit $LASTEXITCODE $o" }

# with an unpacker available: it is called on a copy, then the unpacked copy is taken apart
'@copy /y %5 %4 >nul' | Set-Content -Encoding ascii "$tmp\fakeupx.cmd"
$env:CODEVIZ_UPX = "$tmp\fakeupx.cmd"
$before = (Get-FileHash $upx).Hash
$o = & $Exe binary $upx --name unpacked 2>&1 | Out-String
$data = "$tmp\out\unpacked\data.json"
if ($LASTEXITCODE -eq 0 -and (Test-Path $data)) {
  $d = Get-Content $data -Raw | ConvertFrom-Json
  if ($d.units.Count -gt 20 -and $d.footer -match 'packed with UPX') { Ok "with an unpacker: unpacks a copy, then builds the page ($($d.units.Count) functions) and says so" } else { Bad 'page built but not as expected' }
} else { Bad "unpack flow: exit $LASTEXITCODE $o" }
if ((Get-FileHash $upx).Hash -eq $before) { Ok 'the original file is not modified' } else { Bad 'the original was changed' }

# an unpacker that fails
'@exit /b 1' | Set-Content -Encoding ascii "$tmp\badupx.cmd"; $env:CODEVIZ_UPX = "$tmp\badupx.cmd"
$o = & $Exe binary $upx --name bad 2>&1 | Out-String
if ($LASTEXITCODE -eq 1 -and $o -match 'could\s+not\s+unpack') { Ok 'unpacker fails -> explained (altered UPX header)' } else { Bad "failed unpack: exit $LASTEXITCODE $o" }

# the real thing, when UPX is here: pack a real program, then check codeviz gets back exactly what the unpacked one gives
$real = Join-Path (Split-Path $PSScriptRoot) 'upx.exe'
$plain = Join-Path $PSScriptRoot 'fixtures\pair\v1'; $ref = Join-Path $PSScriptRoot 'fixtures\pair\v1.ghidra.json'
if ((Test-Path $real) -and (Test-Path $plain) -and (Test-Path $ref)) {
  & $real -q -o "$tmp\v1_packed" $plain 2>&1 | Out-Null
  $env:CODEVIZ_UPX = 'none'; $o = & $Exe binary "$tmp\v1_packed" 2>&1 | Out-String
  if ($LASTEXITCODE -eq 2 -and $o -match 'packed\s+with\s+UPX') { Ok 'a program really packed by UPX is recognised' } else { Bad "real UPX detection: exit $LASTEXITCODE" }
  $env:CODEVIZ_UPX = $real
  & $Exe binary "$tmp\v1_packed" --name realupx 2>&1 | Out-Null; $c1 = $LASTEXITCODE
  & $Exe binary $plain --reuse $ref --name plainref 2>&1 | Out-Null
  if ($c1 -eq 0 -and (Test-Path "$tmp\out\realupx\data.json")) {
    $a = (Get-Content "$tmp\out\realupx\data.json" -Raw | ConvertFrom-Json).units; $b = (Get-Content "$tmp\out\plainref\data.json" -Raw | ConvertFrom-Json).units
    if (($a | ConvertTo-Json -Depth 20 -Compress) -eq ($b | ConvertTo-Json -Depth 20 -Compress)) { Ok "real UPX: unpacked and taken apart, identical to the never-packed program ($($a.Count) functions)" } else { Bad 'real UPX: result differs from the never-packed program' }
  } else { Bad "real UPX unpack: exit $c1" }
} else { '  skip  real-UPX check (upx.exe is not beside codeviz.exe)' }

$env:CODEVIZ_UPX = $null; $env:CODEVIZ_OUT = $null
Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
if ($fail) { exit 1 }
