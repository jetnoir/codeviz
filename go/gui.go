package main

// The desktop app: a window (WebView2, which ships with Windows 11) showing the home screen and the pages.
// Everything it does goes through the same local API as `codeviz serve`, on a private port.

import (
	"os"
	"path/filepath"

	webview2 "github.com/jchv/go-webview2"
)

// runApp opens the window. start is the page to show first ("" = the home screen).
func runApp(start string) error {
	type started struct {
		url string
		s   *server
	}
	ready := make(chan started, 1)
	failed := make(chan error, 1)
	go func() {
		failed <- serve(0, true, func(url string, s *server) { ready <- started{url, s} })
	}()
	var st started
	select {
	case st = <-ready:
	case err := <-failed:
		return err
	}
	data := filepath.Join(exeDir(), "out")
	if d, err := os.UserConfigDir(); err == nil {
		data = filepath.Join(d, "codeviz", "webview")
	}
	width, height := windowSize(1500, 950)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug: os.Getenv("CODEVIZ_DEBUG") != "", AutoFocus: true, DataPath: data,
		WindowOptions: webview2.WindowOptions{Title: "codeviz", Width: width, Height: height, Center: true, IconId: 1}, // icon #1 is compiled into the exe
	})
	if w == nil {
		return fail(1, "Could not open the window. codeviz needs the Microsoft Edge WebView2 Runtime, which is part of Windows 11. "+
			"If it has been removed, reinstall it from Microsoft, or use the command line: codeviz help")
	}
	defer w.Destroy()
	st.s.owner = func() uintptr { return uintptr(w.Window()) }
	w.Navigate(st.url + "/" + start)
	w.Run()
	return nil
}
