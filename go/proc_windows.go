package main

// Small Windows-only helpers: hidden child processes, console attach, message box, file dialogs.

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	user32            = syscall.NewLazyDLL("user32.dll")
	comdlg32          = syscall.NewLazyDLL("comdlg32.dll")
	shell32           = syscall.NewLazyDLL("shell32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
	procMessageBoxW   = user32.NewProc("MessageBoxW")
	procGetOpenFile   = comdlg32.NewProc("GetOpenFileNameW")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)

// hideWindow stops helper programs (wsl, Ghidra) flashing a console window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// attachConsole lets the windowed build print to the terminal it was started from.
func attachConsole() {
	if h, err := syscall.GetStdHandle(syscall.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != syscall.InvalidHandle {
		return // already has somewhere to write (console build, or output is redirected)
	}
	if r, _, _ := procAttachConsole.Call(^uintptr(0)); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout, os.Stderr = f, f
		}
	}
}

func fatalBox(msg string) {
	t, _ := syscall.UTF16PtrFromString("codeviz")
	m, _ := syscall.UTF16PtrFromString(msg)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

// pickFile shows the standard Open dialog. kind: "source", "binary" or "json". Returns "" if cancelled.
func pickFile(owner uintptr, title, kind string) string {
	filter := "All files\x00*.*\x00\x00"
	switch kind {
	case "source":
		filter = "C and C++ source\x00*.c;*.cc;*.cpp;*.cxx;*.h\x00All files\x00*.*\x00\x00"
	case "binary":
		filter = "Programs and libraries\x00*.exe;*.dll;*.sys;*.so;*.o;*.elf;*.bin;*.dylib\x00All files\x00*.*\x00\x00"
	case "json":
		filter = "JSON\x00*.json\x00All files\x00*.*\x00\x00"
	}
	buf := make([]uint16, 4096)
	f16 := utf16z(filter)
	t16, _ := syscall.UTF16PtrFromString(title)
	ofn := openFileName{lpstrFilter: &f16[0], lpstrFile: &buf[0], nMaxFile: uint32(len(buf)), lpstrTitle: t16, hwndOwner: owner,
		flags: 0x00001000 | 0x00000800 | 0x00000008 | 0x00080000} // FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR | EXPLORER
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	if r, _, _ := procGetOpenFile.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// utf16z encodes a string that contains embedded NULs (dialog filters).
func utf16z(s string) []uint16 {
	out := make([]uint16, 0, len(s)+1)
	for _, r := range s {
		if r < 0x10000 {
			out = append(out, uint16(r))
		}
	}
	return append(out, 0)
}

// openInShell opens a folder in Explorer, or a file with its default program.
func openInShell(path string) {
	p, _ := syscall.UTF16PtrFromString(path)
	v, _ := syscall.UTF16PtrFromString("open")
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(p)), 0, 0, 1)
}

// windowSize makes the process DPI-aware (sharp text on scaled displays) and returns a window size in real
// pixels for the wanted size at 100%, kept inside the screen.
func windowSize(w, h int) (uint, uint) {
	user32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3)) // -4: per-monitor aware, v2
	dpi, _, _ := user32.NewProc("GetDpiForSystem").Call()
	if dpi < 96 {
		dpi = 96
	}
	sw, _, _ := user32.NewProc("GetSystemMetrics").Call(0)
	sh, _, _ := user32.NewProc("GetSystemMetrics").Call(1)
	W, H := w*int(dpi)/96, h*int(dpi)/96
	if sw > 0 && W > int(sw)*94/100 {
		W = int(sw) * 94 / 100
	}
	if sh > 0 && H > int(sh)*88/100 {
		H = int(sh) * 88 / 100
	}
	return uint(W), uint(H)
}
