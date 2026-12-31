# Build codeviz. Needs Go (https://go.dev). Run:  powershell -ExecutionPolicy Bypass -File D:\codeviz\build.ps1
#   codeviz.exe        the desktop app (also runs every command; windowed, so it opens no console)
#   codeviz-cli.exe    the very same program built for the console, for scripts and terminals
#   codeviz-setup.exe  the installer: both programs and the docs, for one user, no admin rights
param([string]$Version = '1.0.0', [switch]$NoSetup)
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$go = "$root\go"
$winres = 'github.com/tc-hib/go-winres@v0.3.3'
function Step($what, [scriptblock]$run) { & $run; if ($LASTEXITCODE) { throw "$what failed" } }

# the viewer, the Ghidra script and the 3D library are compiled into the program
Copy-Item "$root\viewer\template.html"        "$go\assets\template.html" -Force
Copy-Item "$root\ghidra\CodevizExport.java"   "$go\assets\CodevizExport.java" -Force
Copy-Item "$root\tests\lib\three.min.js"      "$go\assets\three.min.js" -Force
Copy-Item "$root\tests\lib\OrbitControls.js"  "$go\assets\OrbitControls.js" -Force

Push-Location $go
try {
  # icon (drawn by code, at each size) + version details + manifest -> a resource file the compiler links in
  Step 'icon'      { go run ./tools/mkicon "$go\winres" }
  Copy-Item "$go\winres\icon*.png" "$go\setup\winres\" -Force
  Step 'resources' { go run $winres make --in "$go\winres\winres.json" --out "$go\rsrc" --arch amd64 --file-version "$Version.0" --product-version "$Version.0" }

  Step 'go vet'    { go vet ./... }
  Step 'go test'   { go test ./... }
  $x = "-s -w -X main.version=$Version"
  Step 'build app' { go build -trimpath -ldflags "$x -H windowsgui" -o "$root\codeviz.exe" . }
  Step 'build cli' { go build -trimpath -ldflags $x -o "$root\codeviz-cli.exe" . }

  if (-not $NoSetup) {
    # the installer carries the programs and the docs, gzip-compressed
    Remove-Item "$go\setup\payload\*" -Force -ErrorAction SilentlyContinue
    foreach ($f in 'codeviz.exe', 'codeviz-cli.exe', 'README.md', 'MANUAL.md', 'API.md', 'THIRD_PARTY.md') {
      $in = [IO.File]::OpenRead("$root\$f"); $out = [IO.File]::Create("$go\setup\payload\$f.gz")
      $gz = New-Object IO.Compression.GZipStream $out, ([IO.Compression.CompressionLevel]::Optimal)
      $in.CopyTo($gz); $gz.Dispose(); $out.Dispose(); $in.Dispose()
    }
    Push-Location "$go\setup"
    try {
      Step 'setup resources' { go run $winres make --in "$go\setup\winres\winres.json" --out "$go\setup\rsrc" --arch amd64 --file-version "$Version.0" --product-version "$Version.0" }
      Step 'build setup'     { go build -trimpath -ldflags "$x -H windowsgui" -o "$root\codeviz-setup.exe" . }
    } finally { Pop-Location }
  }
} finally { Pop-Location }
Get-Item "$root\codeviz.exe", "$root\codeviz-cli.exe", "$root\codeviz-setup.exe" -ErrorAction SilentlyContinue | ForEach-Object { "{0,-18} {1:N1} MB" -f $_.Name, ($_.Length / 1MB) }
