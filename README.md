<p align="center">
  <img src="art/banner.svg" alt="codeviz — a 3-D atlas of code and the machine instructions it becomes" width="100%">
</p>

# codeviz

Turn **source code** or a **compiled program** into a 3D model you can spin and explore: the code on the ground, the machine instructions standing up as towers, and threads showing which line became which instructions. It can also **compare two versions** and light up exactly what changed.

codeviz is a single Windows 11 program written in Go. Double-click `codeviz.exe` and you get a desktop app. The same file is also a command-line tool and a local API.

| Example | Made with | Live page |
|---|---|---|
| lwIP `icmp.c`, plain vs optimised, with a security lens | From source | [live demo](https://jetnoir.github.io/codeviz/demos/icmp/) |
| Ubuntu's `ping`, stripped, no source | From a program | [live demo](https://jetnoir.github.io/codeviz/demos/ping/) |
| lwIP `icmp.c` 2.1.0 → 2.2.0 | Compare (source) | [live demo](https://jetnoir.github.io/codeviz/demos/icmp_diff/) |
| Two stripped builds of a small program, one patched | Compare (programs) | [live demo](https://jetnoir.github.io/codeviz/demos/pair_diff/) |

- Using the app and reading a page: [MANUAL.md](MANUAL.md)
- Driving it from scripts or an agent: [API.md](API.md)
- A ready-made briefing for an AI model doing security research with it: [LLM_PROMPT.md](LLM_PROMPT.md)
- What each file is: [MANIFEST.md](MANIFEST.md)
- Other people's software inside it: [THIRD_PARTY.md](THIRD_PARTY.md)

## See it

**Source → machine code** — lwIP `icmp.c` on the ground, its compiled functions standing as towers, and gcc's debug line-table drawn as the threads between them:

![codeviz: source to machine code](docs/screenshots/01-source-to-machine.jpg)

**The security lens** — an at-a-glance STRIDE / CIA reading pinned onto the model:

![codeviz: the security lens](docs/screenshots/02-security-lens.jpg)

**Comparing two versions** — green is only in the new build, red only in the old; a freshly added compare-and-branch is the usual shape of a security fix:

![codeviz: comparing two versions](docs/screenshots/03-version-diff.jpg)

## Install it

Run **`codeviz-setup.exe`** and say Yes. That's all.

- It installs **just for you**, in `%LOCALAPPDATA%\Programs\codeviz`. No administrator rights, no UAC prompt.
- You get a **Start menu** entry (and `codeviz` works from Win+R).
- The pages you build are kept in **Documents\codeviz**.
- To remove it: **Settings > Apps > Installed apps > codeviz > Uninstall**. Your pages and settings are left alone.

Options, for scripted installs: `/S` (silent), `/D=C:\some\folder` (install there), `/DESKTOP` (add a desktop shortcut).

The program is not code-signed, so the first time you run Setup, Windows SmartScreen may say it doesn't recognise it. Choose **More info > Run anyway**.

You don't have to install. `codeviz.exe` also runs straight from its folder (the "portable" way, used below). Run like that, it keeps pages in an `out` folder beside itself when one exists.

## Start it

From the Start menu, or double-click **`D:\codeviz\codeviz.exe`**, or:

```powershell
D:\codeviz\codeviz.exe
```

The home screen has three boxes: **From source**, **From a program** and **Compare two versions**. Choose a file, press the button, and the page opens in the same window. Everything you build is listed under **Your pages**.

## What's inside the one file, and what isn't

Inside `codeviz.exe` (about 9 MB, nothing to install):

- the desktop window (it uses WebView2, which is part of Windows 11)
- the whole pipeline: reading compiled objects and their debug information, a built-in x86-64 disassembler, the diff engine
- the 3D viewer and its 3D library, so pages open with no internet
- the Ghidra script it needs
- the command line and the HTTP API

Two helpers it uses but cannot contain:

| Needed for | Helper | On this PC |
|---|---|---|
| From source | A C compiler. codeviz uses **gcc inside WSL**, found automatically | Ubuntu-24.04 |
| From a program, and comparing programs | **Ghidra** and a **JDK 21+**, run natively on Windows | Install separately; set the folder under **Settings** |
| Opening programs packed with UPX (optional) | **UPX** (`upx.exe`), from upx.github.io | `D:\codeviz\upx.exe` (5.3.1) |

The home screen shows a green dot for each one it found. Check from a terminal with:

```powershell
D:\codeviz\codeviz-cli.exe doctor
```

If something is in a different place, set it under **Settings** on the home screen.

## Command line

`codeviz-cli.exe` is the very same program built for terminals and scripts. (`codeviz.exe` accepts the same commands, but as a windowed program it does not hold your terminal while it works.)

```powershell
D:\codeviz\codeviz-cli.exe source D:\some\file.c -- -I D:\some\include
```

```powershell
D:\codeviz\codeviz-cli.exe binary D:\some\program.exe
```

```powershell
D:\codeviz\codeviz-cli.exe diff binary D:\old\program.exe D:\new\program.exe
```

```powershell
D:\codeviz\codeviz.exe open icmp
```

| Command | What it does |
|---|---|
| `source <file> [--levels O0,O2] [--cwd DIR] [--cc gcc] -- <compiler flags>` | Compile one C/C++ file at each level; exact line for every instruction |
| `binary <file> [--max N] [--keep f.json] [--reuse f.json]` | Decompile with Ghidra; one building per function |
| `diff source <old> <new> [--levels …] -- <flags>` | Compare two versions of a source file |
| `diff binary <old> <new> [--keep-old/--keep-new f] [--reuse-old/--reuse-new f]` | Compare two programs |
| `open <page>` | Open the app straight on a page you have built |
| `summary <page>` | Print the short JSON summary of a page (functions, sizes, calls, diff signals) |
| `serve [--port 8770]` | The local HTTP API |
| `doctor` | Check the compiler, Ghidra and Java are found |

Every build command also takes `--name`, `--out`, `--extras notes.json` and `--inline`. Paths can be Windows (`D:\x`) or WSL (`/home/me/x`). Exit code 0 means a page was written, 2 means bad input, 1 means a step failed. Nothing is written when it fails.

- **`--keep` / `--reuse`** save and reload the slow Ghidra step, so rebuilding a page takes a second.
- **`--extras`** lays your own notes over a page: `title`, `lede`, `footerLink`, `alias`, `tour` (named stops) and `security` (a STRIDE/CIA lens). See `examples\icmp\extras.json`.

The app always shows a page with the viewer built into the program, so pages you made earlier pick up new features without being rebuilt. (The `index.html` saved in a page's folder is the viewer as it was when the page was made: rebuild the page to refresh a copy you intend to share.)

Pages land in `D:\codeviz\out\<name>\`. Small ones are a single `index.html`; big ones keep their data beside it in `data.json`. A page folder is self-contained: copy it, share it, or publish it.

## How it works

Both kinds of input become the same simple shape, and one viewer draws it:

```
units[]   one per source file, or one per function of a program
  src[], kinds[]      the lines, and what each is (code / comment / directive / compiled out)
  funcs[]             name + line range
  asm{level: [...]}   functions -> instructions: address, mnemonic, operands, class, bytes,
                      line (l), "nearby" flag (g), jump target (t), callee (s), inlined-from (f),
                      differs-between-versions (d)
```

- **From source.** The file is compiled with `-g`. codeviz then reads the object file itself: Go's standard library for ELF and DWARF, its x86 disassembler for the instructions, the DWARF line table for "which line", the inlining records for "pasted in from where", and the relocation table for call targets. `gcc -E` shows which lines an `#if` removed.
- **From a program.** The embedded script asks Ghidra's decompiler which addresses each line of its output came from. That ties about half of all instructions to a line directly. The rest (mostly argument set-up) are attached to the nearest tagged line and **marked "nearby"**, so a real link is never confused with an inferred one.
- **Packed programs.** Before starting Ghidra, codeviz checks for the marks common packers leave. A UPX-packed program is unpacked first (a copy, never run) if `upx.exe` is available: beside `codeviz.exe`, on the PATH, in WSL, or set under Settings. Protectors such as Themida and VMProtect are named and refused, because they can only be undone by running the program.
- **Comparing.** Functions are paired by name, then by identical code, then by similarity. Instructions are compared with addresses and jump targets masked, so code that merely moved is not "changed". A function that gains a compare-and-branch is flagged: that is the usual shape of a security fix.
- Calls to functions that trust the caller about sizes (`strcpy`, `memcpy`, `recv`…) are marked orange as *worth a second look*. That is a reading aid, not a bug claim.
- **Security lens.** Every page has a STRIDE / CIA lens. It is worked out in the viewer from what the code calls (about twenty kinds of call, Linux and Windows names), plus protections the build already has and, on comparisons, newly added checks. Hand-written findings supplied with `--extras` replace it. Automatic findings are places to look, not verdicts.

## Build it yourself

Needs Go 1.26 or newer.

```powershell
powershell -ExecutionPolicy Bypass -File D:\codeviz\build.ps1
```

This draws the icon, compiles it in with the version details, copies the viewer, the Ghidra script and the 3D library into `go\assets`, runs `go vet` and the unit tests, and writes `codeviz.exe`, `codeviz-cli.exe` and `codeviz-setup.exe` (which carries the other two and the docs). Set the version with `-Version 1.2.0`; skip the installer with `-NoSetup`. To change how pages look, edit `viewer\template.html` and rebuild. The home screen is `go\assets\home.html`.

## Tests

```powershell
powershell -ExecutionPolicy Bypass -File D:\codeviz\tests\run_go_tests.ps1
```

Must print `ALL GREEN`. It builds, runs the unit tests, checks bad input fails loudly, runs 23 checks on the HTTP API (including the safety rules), installs and uninstalls under a test name to prove both are clean, and checks the Go program gives the **same answers as the original Python version** on four reference pages: about 11,000 instructions compared, two of the pages identical as data.

## The Python version

codeviz began as Python (`codeviz.py`, `cvdiff.py`, `cvapi.py`), run inside WSL. It is kept as the reference the Go program is tested against, and still works (`codeviz-py.cmd`, or `bash tests/run_tests.sh` for its own tests). New work goes into the Go program. Where they differ, Go is right: it recognises `xchg ax,ax` as padding, names the target of a tail-call jump, and measures every instruction's real length.

## Limits, honestly

- **"From source" needs WSL with gcc**, and reads x86-64 Linux objects. There is no Windows-native compiler path yet (MSVC or MinGW objects are a different format).
- **One source file per run.** Whole projects are not wired up.
- **Decompiled C is Ghidra's guess.** Good for finding your way round, not ground truth. Names like `FUN_00103b90` are placeholders.
- **Optimised line tables are approximate by nature.** One instruction can serve several lines but is credited to one.
- **Pairing in a diff is a best guess for nameless functions.** A wrong pairing shows as a function that is almost all red and green. Builds made with different compilers or flags show far more "changes" than the source has.
- **Packed programs.** Only UPX is unpacked, and only when the UPX tool is present. A packer codeviz doesn't recognise by name still ends in "found no code in it", with a note if the file looks scrambled.
- **Size.** Fine for hundreds of functions. Tens of thousands need `--max` before it is pleasant.
- **Sharing.** A page contains the code it shows. Keep pages for embargoed or closed-source targets private.

## Not built yet

- Crash or coverage overlay (ASan report, drcov, llvm-cov).
- Programs that already carry debug information (use their own line table instead of Ghidra).
- Python / Java / .NET bytecode.
- Code signing (needs a certificate, which costs money). Until then, Windows SmartScreen may warn the first time.
- Automatic updates. To update, run a newer `codeviz-setup.exe` over the top.
