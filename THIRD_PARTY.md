# Third-party software in codeviz

`codeviz.exe` and `codeviz-cli.exe` are built from the code in `go\` and include the following. Their full licence texts are in each project's repository.

| Part | Used for | Licence | Copyright |
|---|---|---|---|
| [Go](https://go.dev) standard library and runtime | The program itself; reading ELF and DWARF | BSD 3-Clause | The Go Authors |
| [golang.org/x/arch](https://pkg.go.dev/golang.org/x/arch) | The x86-64 disassembler | BSD 3-Clause | The Go Authors |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) | Windows folders and registry | BSD 3-Clause | The Go Authors |
| [go-webview2](https://github.com/jchv/go-webview2) | The desktop window | MIT | John Chadwick |
| [go-winloader](https://github.com/jchv/go-winloader) | Used by go-webview2 | ISC | John Chadwick |
| [go-difflib](https://github.com/pmezard/go-difflib) | Comparing listings and instructions | BSD 3-Clause | Patrick Mezard |
| [three.js](https://threejs.org) r128, with OrbitControls | Drawing the 3D model | MIT | Three.js Authors |

Not included, but used if present on your computer: **Ghidra** (Apache 2.0, National Security Agency), a **JDK**, **WSL**, **gcc** and **UPX** (GPL 2 or later, with its own exception; Markus Oberhumer, Laszlo Molnar and John Reiser). codeviz runs them; it does not ship them, and the installer does not contain them.

Pages you build contain the code you gave codeviz. Whether you may share a page depends on that code's licence, not on codeviz.

The example pages use `icmp.c` from **lwIP** 2.1.0 and 2.2.0 (BSD 3-Clause, Swedish Institute of Computer Science), with its licence header intact.
