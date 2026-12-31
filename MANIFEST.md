# Manifest

Everything in `D:\codeviz`. **Edit** = source. **Built** = made by `build.ps1`. **Generated** = made by running the tool.

## The program

| Path | What it is | Kind |
|---|---|---|
| `codeviz.exe` | The desktop app. Also runs every command | Built |
| `codeviz-cli.exe` | The same program built for terminals and scripts | Built |
| `codeviz-setup.exe` | The installer. Carries both programs and the docs; also acts as the uninstaller | Built |
| `upx.exe` | UPX 5.3.1, so the app can open UPX-packed programs. A copy of the one in `tools/upx/`. Not part of codeviz and not in the installer | Downloaded |
| `tools/upx/` | The official UPX 5.3.1 release as downloaded (zip, licence, docs), checksum verified | Downloaded |
| `build.ps1` | Builds all three: icon, resources, assets, `go vet`, unit tests, compile, installer | Edit |
| `go/main.go` | Start-up: app, command line or API. Argument parsing | Edit |
| `go/types.go` | The data format, instruction classes, path conversion | Edit |
| `go/source.go` | "From source": compiles in WSL, classifies lines, finds functions | Edit |
| `go/elfobj.go` | Reads a compiled object natively: disassembly, DWARF lines and inlining, relocations | Edit |
| `go/clex.go` | Just enough C lexing: strip comments and strings, match braces | Edit |
| `go/binary.go` | "From a program": runs Ghidra natively, ties lines to instructions | Edit |
| `go/packer.go` | Recognises packed programs; unpacks UPX when the tool is present | Edit |
| `go/diff.go` | The diff engine: pair functions, diff instructions, merge listings | Edit |
| `go/output.go` | Writes a page, per-unit statistics, the short summary | Edit |
| `go/api.go` | The local HTTP API, and the back end of the app | Edit |
| `go/gui.go` | The desktop window (WebView2) | Edit |
| `go/config.go` | Settings, and finding the compiler, Ghidra and Java | Edit |
| `go/proc_windows.go` | Windows bits: file picker, hidden helper processes, DPI, Explorer | Edit |
| `go/core_test.go` | Unit tests | Edit |
| `go/setup/main.go` | The installer and uninstaller: per-user, no admin rights | Edit |
| `go/tools/mkicon/main.go` | Draws the icon at each size | Edit |
| `go/winres/winres.json`, `go/setup/winres/winres.json` | Icon, version details and manifest for the app and for Setup | Edit |
| `go/winres/icon*.png`, `go/*.syso`, `go/setup/*.syso`, `go/setup/payload/` | Made by `build.ps1`: icon images, compiled resources, the installer's compressed contents | Built |
| `go/assets/home.html` | The app's home screen | Edit |
| `go/assets/template.html`, `CodevizExport.java`, `three.min.js`, `OrbitControls.js` | Copies made by `build.ps1` so they can be compiled in. Edit the originals below | Built |
| `go/go.mod`, `go/go.sum` | Go module and its three dependencies (WebView2 binding, difflib port, x86 disassembler) | Edit |

## Shared by both versions

| Path | What it is | Kind |
|---|---|---|
| `viewer/template.html` | The page: 3D scene, city, inspector, findings, security lens, diff view. Driven entirely by the data | Edit |
| `ghidra/CodevizExport.java` | Ghidra headless script: decompiled lines + their address ranges + every instruction | Edit |
| `examples/icmp/` | The lwIP icmp.c example: `run.sh` and `extras.json` (title, tour, 12 STRIDE/CIA findings) | Edit |
| `examples/diffs.sh` | Builds the two diff examples | Edit |
| `examples/hello/hello.c` | A four-line program for quick tries | Edit |

## Tests

| Path | What it is | Kind |
|---|---|---|
| `tests/run_go_tests.ps1` | Everything for the Go program. Must print ALL GREEN | Edit |
| `tests/go_parity.ps1`, `go_parity.py` | Builds four reference pages with Go and compares each with the Python build | Edit |
| `tests/api_tests.py` | HTTP API checks. `--exe` points it at the Go program; without it, the Python one | Edit |
| `tests/packer_tests.ps1` | Packed-program checks, using crafted samples and a stand-in unpacker | Edit |
| `tests/snap_window.ps1` | Saves a picture of the app's window (only that window) | Edit |
| `tests/run_tests.sh` | The Python reference's own suite (run in WSL) | Edit |
| `tests/unit_tests.py`, `check_data.py`, `check_diff.py`, `parity_icmp.py` | Parts of that suite | Edit |
| `tests/fixtures/make_pair.sh`, `get_icmp_old.sh` | Build the stripped test pair with known changes; fetch lwIP 2.1.0's icmp.c | Edit |
| `tests/fixtures/pair/` | The pair (`v1`, `v2`), sources, truth tables, saved Ghidra exports | Generated |
| `tests/serve.py`, `tests/lib/` | Offline preview server for the Python version; the 3D library (three.js r128) | Edit / downloaded |

## The Python reference version

| Path | What it is | Kind |
|---|---|---|
| `codeviz.py`, `cvdiff.py`, `cvapi.py` | The original implementation: tool, diff engine, HTTP API | Edit |
| `codeviz-py.cmd` | Runs it from Windows (inside WSL) | Edit |
| `backends/ghidra_run.sh`, `backends/peek.py` | Its Ghidra runner; a quick look at a raw export | Edit |

## Output and docs

| Path | What it is | Kind |
|---|---|---|
| `out/icmp/`, `out/ping/`, `out/icmp_diff/`, `out/pair_diff/` | The four reference pages (built by the Python version; the Go parity test compares against them). `out/ping/ghidra.json` is a saved Ghidra export | Generated |
| `publish/` | Fresh copies of the four example pages, built by the Go program, as last published | Generated |
| `README.md`, `MANUAL.md`, `API.md`, `MANIFEST.md`, `THIRD_PARTY.md` | Docs, and the licences of the software inside | Docs |
| `LLM_PROMPT.md` | A briefing to paste into an AI model so it can use codeviz for security research | Docs |

## Outside the folder

- After installing: `%LOCALAPPDATA%\Programs\codeviz\` (the programs), a Start menu shortcut, an entry under Installed apps, and `Documents\codeviz\` (your pages).
- `%APPDATA%\codeviz\settings.json`: the app's settings (only written when you press Save). `%APPDATA%\codeviz\webview\`: the window's browser data.
- Ghidra and a JDK, wherever you installed them (set their location under **Settings** if codeviz can't find them). Nothing there is changed.
- `~/icmpviz/` in WSL: the lwIP checkout for the icmp examples.
- `D:\.claude\launch.json`: preview entries used while developing (`codeviz-app`, `codeviz-test`).
- `D:\icmp_viz`: the first hand-built version. Its `build/data.json` anchors the Python parity test.
- Published pages: icmp `3051cb22-edbd-4c70-b40b-5b4182a6bbe9`, ping `9e91cb48-d42b-495e-8121-5fd2b91721fc`, icmp diff `761411d4-1db4-4a2a-ae02-6afce534af41`, binary diff demo `ea91462d-90fd-4983-8158-dea985b8b33f`.
