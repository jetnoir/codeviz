# Build the four reference pages with the Go program and compare each with the Python reference build in out\.
# Usage: powershell -ExecutionPolicy Bypass -File D:\codeviz\tests\go_parity.ps1 [-Exe path]
param([string]$Exe = "D:\codeviz\codeviz-cli.exe")
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
$tmp = Join-Path $env:TEMP "codeviz_parity"
Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
$env:CODEVIZ_OUT = $tmp
$fail = 0
$L = '/root/icmpviz/lwip'
$flags = @('-fno-stack-protector','-fcf-protection=none','-fno-asynchronous-unwind-tables','-I','src/include','-I','contrib/ports/unix/port/include','-I','contrib/examples/example_app')
$P = "$root\tests\fixtures\pair"

function Check($label, $mode, $ref, $got) {
  $o = & python -I "$root\tests\go_parity.py" $mode $ref $got 2>&1
  if ($LASTEXITCODE -eq 0) { "  ok    $label  ($(@($o)[-1]))" } else { "  FAIL  $label"; $o | ForEach-Object { "        $_" }; $script:fail = 1 }
}

& $Exe source "$L/src/core/ipv4/icmp.c" --cwd $L --extras "$root\examples\icmp\extras.json" --out "$tmp\icmp" -- @flags | Out-Null
Check 'icmp.c from source (798 instructions, two levels)' source "$root\out\icmp\data.json" "$tmp\icmp\data.json"

& $Exe diff source /root/icmpviz/old/icmp.c "$L/src/core/ipv4/icmp.c" --cwd $L --old-label 'icmp.c (lwIP 2.1.0)' --new-label 'icmp.c (lwIP 2.2.0)' --name icmp_diff -- @flags | Out-Null
Check 'icmp.c 2.1.0 -> 2.2.0 source diff' source "$root\out\icmp_diff\data.json" "$tmp\icmp_diff\data.json"

& $Exe binary "\\wsl.localhost\Ubuntu-24.04\usr\bin\ping" --reuse "$root\out\ping\ghidra.json" --name ping | Out-Null
Check 'ping, stripped binary (9209 instructions)' exact "$root\out\ping\data.json" "$tmp\ping\data.json"

& $Exe diff binary "$P\v1" "$P\v2" --reuse-old "$P\v1.ghidra.json" --reuse-new "$P\v2.ghidra.json" --old-label 'demo v1 (stripped)' --new-label 'demo v2 (stripped)' --name pair_diff | Out-Null
Check 'stripped binary diff' exact "$root\out\pair_diff\data.json" "$tmp\pair_diff\data.json"

Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
if ($fail) { "GO PARITY: FAILED"; exit 1 } else { "GO PARITY: ALL MATCH" }
