package main

// Settings: where the helpers live and where pages go. Stored in %APPDATA%\codeviz\settings.json.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

type Settings struct {
	GhidraDir string `json:"ghidra_dir"` // folder that contains support\analyzeHeadless.bat
	JavaHome  string `json:"java_home"`  // a JDK 21+, for Ghidra (blank = use JAVA_HOME / PATH)
	WSLDistro string `json:"wsl_distro"` // WSL distribution that has gcc (blank = pick one)
	OutDir    string `json:"out_dir"`    // where pages are written
	UPXPath   string `json:"upx_path"`   // upx.exe, for unpacking UPX-packed programs (optional)
}

var cfg Settings

func exeDir() string {
	p, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(p)
}

func settingsPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = exeDir()
	}
	return filepath.Join(d, "codeviz", "settings.json")
}

func exists(p string) bool { _, err := os.Stat(p); return p != "" && err == nil }

func loadSettings() {
	cfg = Settings{}
	if b, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(b, &cfg)
	}
	if v := os.Getenv("GHIDRA_INSTALL_DIR"); v != "" && cfg.GhidraDir == "" {
		cfg.GhidraDir = v
	}
	if cfg.GhidraDir == "" {
		cands := []string{`C:\ghidra`, `C:\Program Files\ghidra`}
		for _, pat := range []string{`C:\ghidra\ghidra_*`, `C:\Program Files\ghidra\ghidra_*`} {
			if m, _ := filepath.Glob(pat); len(m) > 0 {
				cands = append(cands, m...)
			}
		}
		for _, g := range cands {
			if exists(filepath.Join(g, "support", "analyzeHeadless.bat")) {
				cfg.GhidraDir = g
				break
			}
		}
	}
	if cfg.JavaHome == "" && os.Getenv("JAVA_HOME") == "" {
		for _, pat := range []string{`C:\Program Files\Eclipse Adoptium\jdk-21*`, `C:\Program Files\Java\jdk-21*`, `C:\Program Files\Microsoft\jdk-21*`} {
			if m, _ := filepath.Glob(pat); len(m) > 0 && exists(filepath.Join(m[0], "bin", "java.exe")) {
				cfg.JavaHome = m[0]
				break
			}
		}
	}
	if v := os.Getenv("CODEVIZ_OUT"); v != "" {
		cfg.OutDir = v
	}
	if cfg.OutDir == "" {
		cfg.OutDir = defaultOutDir()
	}
}

// defaultOutDir is where pages go unless Settings says otherwise: an "out" folder beside the program if there
// is one (the portable layout), otherwise Documents\codeviz (the installed layout, so pages survive an uninstall).
func defaultOutDir() string {
	if beside := filepath.Join(exeDir(), "out"); exists(beside) {
		return beside
	}
	if docs, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil && docs != "" {
		return filepath.Join(docs, "codeviz")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Documents", "codeviz")
	}
	return filepath.Join(exeDir(), "out")
}

func saveSettings() error {
	p := settingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(p, b, 0o644)
}

func ghidraHeadless() string { return filepath.Join(cfg.GhidraDir, "support", "analyzeHeadless.bat") }

// wslDistros lists installed WSL distributions (wsl.exe prints UTF-16).
func wslDistros() []string {
	cmd := exec.Command("wsl.exe", "-l", "-q")
	hideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return nil
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	var out []string
	for _, l := range strings.Split(string(utf16.Decode(u)), "\n") {
		if l = strings.TrimSpace(strings.Trim(l, "\ufeff\x00")); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var pickedDistro string

// distro returns the WSL distribution to compile in: the configured one, else the first that has gcc.
func distro() string {
	if cfg.WSLDistro != "" {
		return cfg.WSLDistro
	}
	if pickedDistro != "" {
		return pickedDistro
	}
	ds := wslDistros()
	// try likely general-purpose ones first
	ordered := []string{}
	for _, d := range ds {
		if strings.HasPrefix(strings.ToLower(d), "ubuntu") || strings.HasPrefix(strings.ToLower(d), "debian") {
			ordered = append(ordered, d)
		}
	}
	for _, d := range ds {
		if !strings.HasPrefix(strings.ToLower(d), "ubuntu") && !strings.HasPrefix(strings.ToLower(d), "debian") && !strings.HasPrefix(strings.ToLower(d), "docker") {
			ordered = append(ordered, d)
		}
	}
	for _, d := range ordered {
		cmd := exec.Command("wsl.exe", "-d", d, "--exec", "gcc", "--version")
		hideWindow(cmd)
		if cmd.Run() == nil {
			pickedDistro = d
			return d
		}
	}
	return ""
}

// toolStatus says what is available, for the home screen and `codeviz doctor`.
func toolStatus() map[string]any {
	d := distro()
	gh := exists(ghidraHeadless())
	java := cfg.JavaHome
	if java == "" {
		java = os.Getenv("JAVA_HOME")
	}
	if java == "" {
		if p, err := exec.LookPath("java.exe"); err == nil {
			java = p
		}
	}
	return map[string]any{
		"compiler": d != "", "compiler_detail": map[bool]string{true: "gcc in WSL (" + d + ")", false: "no WSL distribution with gcc was found"}[d != ""],
		"ghidra": gh, "ghidra_detail": map[bool]string{true: cfg.GhidraDir, false: "Ghidra not found: set its folder in Settings"}[gh],
		"java": java != "", "java_detail": map[bool]string{true: java, false: "no Java found: Ghidra needs a JDK 21 or newer"}[java != ""],
		"out_dir": cfg.OutDir, "upx": findUPX() != "",
	}
}
