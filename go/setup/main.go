// codeviz-setup: installs codeviz for the current user. No administrator rights, nothing outside the user's
// own profile. The same program, copied into the install folder as uninstall.exe, removes it again.
//
//	codeviz-setup.exe                 ask, install, offer to start
//	codeviz-setup.exe /S              install silently
//	codeviz-setup.exe /D=C:\some\dir  install there instead of the default
//	codeviz-setup.exe /DESKTOP        also put a shortcut on the desktop
//	uninstall.exe [/S]                remove it (also offered in Settings > Apps > Installed apps)
package main

import (
	"compress/gzip"
	"embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed payload/*
var payload embed.FS

// version is set at build time (build.ps1).
var version = "dev"

const (
	publisher = "codeviz"
	unKey     = `Software\Microsoft\Windows\CurrentVersion\Uninstall\`
	appPaths  = `Software\Microsoft\Windows\CurrentVersion\App Paths\`
)

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	messageBoxW = user32.NewProc("MessageBoxW")
)

const (
	mbOK       = 0x0
	mbYesNo    = 0x4
	mbError    = 0x10
	mbQuestion = 0x20
	mbInfo     = 0x40
	idYes      = 6
)

func box(text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString("codeviz Setup")
	m, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := messageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags|0x10000) // MB_SETFOREGROUND
	return int(r)
}

type options struct {
	silent, desktop, uninstall bool
	dir, id                    string
}

func parse(args []string) options {
	o := options{id: "codeviz"}
	for _, a := range args {
		u := strings.ToUpper(a)
		switch {
		case u == "/S" || u == "/SILENT" || u == "-S":
			o.silent = true
		case u == "/DESKTOP":
			o.desktop = true
		case u == "/UNINSTALL":
			o.uninstall = true
		case strings.HasPrefix(u, "/D="):
			o.dir = strings.Trim(a[3:], `"`)
		case strings.HasPrefix(u, "/ID="): // a different name, so a test install never touches a real one
			o.id = a[4:]
		}
	}
	return o
}

func known(id *windows.KNOWNFOLDERID) string {
	p, _ := windows.KnownFolderPath(id, 0)
	return p
}

func startMenuLink(id string) string {
	return filepath.Join(known(windows.FOLDERID_Programs), id+".lnk")
}
func desktopLink(id string) string { return filepath.Join(known(windows.FOLDERID_Desktop), id+".lnk") }

// shortcut creates a .lnk through the Windows Script Host object (paths go in the environment, so no quoting games).
func shortcut(link, target, dir, desc string) error {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
		"$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:CV_LNK);$s.TargetPath=$env:CV_TARGET;$s.WorkingDirectory=$env:CV_DIR;$s.Description=$env:CV_DESC;$s.IconLocation=$env:CV_TARGET+',0';$s.Save()")
	cmd.Env = append(os.Environ(), "CV_LNK="+link, "CV_TARGET="+target, "CV_DIR="+dir, "CV_DESC="+desc)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	if _, err := os.Stat(link); err != nil {
		return fmt.Errorf("the shortcut was not created")
	}
	return nil
}

// files lists what the installer puts in the folder: the payload names without ".gz".
func files() []string {
	ents, _ := payload.ReadDir("payload")
	var out []string
	for _, e := range ents {
		out = append(out, strings.TrimSuffix(e.Name(), ".gz"))
	}
	return out
}

func extract(name, dir string) error {
	f, err := payload.Open("payload/" + name + ".gz")
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".new")
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, z); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	dst := filepath.Join(dir, name)
	os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil { // the old file is still there: it is in use
		os.Remove(tmp)
		return fmt.Errorf("%s is in use", name)
	}
	return nil
}

func dirSizeKB(dir string) uint32 {
	var n int64
	filepath.Walk(dir, func(_ string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			n += i.Size()
		}
		return nil
	})
	return uint32(n / 1024)
}

func install(o options) error {
	dir := o.dir
	if dir == "" {
		dir = filepath.Join(known(windows.FOLDERID_LocalAppData), "Programs", o.id)
	}
	dir, _ = filepath.Abs(dir)
	if !o.silent {
		msg := fmt.Sprintf("Install codeviz %s?\n\nIt will be installed just for you, in:\n%s\n\nNo administrator rights are needed. The pages you build are kept in Documents\\codeviz.", version, dir)
		if box(msg, mbYesNo|mbQuestion) != idYes {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %v", dir, err)
	}
	for _, name := range files() {
		if err := extract(name, dir); err != nil {
			if strings.Contains(err.Error(), "in use") {
				return fmt.Errorf("codeviz is running. Close it, then run Setup again.")
			}
			return fmt.Errorf("could not write %s: %v", name, err)
		}
	}
	self, _ := os.Executable()
	un := filepath.Join(dir, "uninstall.exe")
	if !strings.EqualFold(self, un) {
		if err := copyFile(self, un); err != nil {
			return fmt.Errorf("could not write the uninstaller: %v", err)
		}
	}
	exe := filepath.Join(dir, "codeviz.exe")
	if err := shortcut(startMenuLink(o.id), exe, dir, "Source code or a program, as a 3D model you can explore"); err != nil {
		return fmt.Errorf("could not create the Start menu shortcut: %v", err)
	}
	if o.desktop {
		if err := shortcut(desktopLink(o.id), exe, dir, "codeviz"); err != nil {
			return fmt.Errorf("could not create the desktop shortcut: %v", err)
		}
	}
	// Settings > Apps > Installed apps
	k, _, err := registry.CreateKey(registry.CURRENT_USER, unKey+o.id, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("could not register the app: %v", err)
	}
	defer k.Close()
	k.SetStringValue("DisplayName", o.id)
	k.SetStringValue("DisplayVersion", version)
	k.SetStringValue("Publisher", publisher)
	k.SetStringValue("InstallLocation", dir)
	k.SetStringValue("DisplayIcon", exe+",0")
	k.SetStringValue("UninstallString", `"`+un+`" /ID=`+o.id)
	k.SetStringValue("QuietUninstallString", `"`+un+`" /S /ID=`+o.id)
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	k.SetDWordValue("EstimatedSize", dirSizeKB(dir))
	// lets Win+R "codeviz" find it
	if a, _, err := registry.CreateKey(registry.CURRENT_USER, appPaths+o.id+".exe", registry.SET_VALUE); err == nil {
		a.SetStringValue("", exe)
		a.SetStringValue("Path", dir)
		a.Close()
	}
	if !o.silent {
		if box("codeviz is installed. You'll find it in the Start menu.\n\nStart it now?", mbYesNo|mbInfo) == idYes {
			c := exec.Command(exe)
			c.Dir = dir
			c.Start()
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func uninstall(o options) error {
	self, _ := os.Executable()
	dir := filepath.Dir(self)
	if k, err := registry.OpenKey(registry.CURRENT_USER, unKey+o.id, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue("InstallLocation"); err == nil && v != "" {
			dir = v
		}
		k.Close()
	}
	if _, err := os.Stat(filepath.Join(dir, "codeviz.exe")); err != nil {
		return fmt.Errorf("codeviz does not seem to be installed in %s", dir)
	}
	if !o.silent && box("Remove codeviz from this computer?\n\nThe pages you built (in Documents\\codeviz) and your settings are left alone.", mbYesNo|mbQuestion) != idYes {
		return nil
	}
	// refuse while it is running: the exe cannot be deleted and a half-removed app is worse than none
	exe := filepath.Join(dir, "codeviz.exe")
	if err := os.Rename(exe, exe+".del"); err != nil {
		return fmt.Errorf("codeviz is running. Close it, then try again.")
	}
	os.Remove(exe + ".del")
	for _, name := range files() { // only what Setup put there: anything else in the folder is yours
		os.Remove(filepath.Join(dir, name))
	}
	os.Remove(startMenuLink(o.id))
	os.Remove(desktopLink(o.id))
	registry.DeleteKey(registry.CURRENT_USER, unKey+o.id)
	registry.DeleteKey(registry.CURRENT_USER, appPaths+o.id+".exe")
	// this program lives in that folder and cannot delete itself while running: a short-lived helper does it
	// after we exit, then removes the folder if it is empty.
	un := filepath.Join(dir, "uninstall.exe")
	c := exec.Command("cmd.exe")
	c.Env = append(os.Environ(), "CV_UN="+un, "CV_DIR="+dir)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, // no window
		CmdLine: `cmd.exe /d /c "ping -n 3 127.0.0.1 >nul & del /f /q "%CV_UN%" & rmdir "%CV_DIR%""`} // given verbatim: cmd has its own quoting rules
	c.Dir = os.TempDir()
	c.Start()
	if !o.silent {
		box("codeviz has been removed.\n\nYour pages and settings were left where they are.", mbOK|mbInfo)
	}
	return nil
}

func main() {
	o := parse(os.Args[1:])
	self, _ := os.Executable()
	if strings.EqualFold(filepath.Base(self), "uninstall.exe") {
		o.uninstall = true
	}
	var err error
	if o.uninstall {
		err = uninstall(o)
	} else {
		err = install(o)
	}
	if err != nil {
		if !o.silent {
			box(err.Error(), mbOK|mbError)
		}
		os.Exit(1)
	}
}
