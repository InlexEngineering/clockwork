package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// browsers are the browsers that can show Clockwork in its own window, best
// first.
var browsers = []string{"msedge.exe", "chrome.exe"}

// openURL opens url in the default browser with ShellExecute, the normal
// Windows way to open a link. (Launching rundll32 for this is a pattern
// antivirus tools treat as suspicious.)
func openURL(url string) error {
	return shellExecute(url, "")
}

// openApp opens url in its own window, without tabs or an address bar,
// using Microsoft Edge's app mode (or Chrome's, if Edge isn't found). It
// falls back to a normal browser tab.
func openApp(url string) error {
	if openAppWindow(url) {
		return nil
	}
	return openURL(url)
}

// openAppWindow opens url in its own window, and reports false if there is no
// browser that can. Always ask for the same size: Edge goes on using the one
// it was first started with.
func openAppWindow(url string) bool {
	for _, exe := range browsers {
		if p := findBrowser(exe); p != "" {
			if err := shellExecute(p, `--app="`+url+`" --window-size=1120,860`); err == nil {
				return true
			}
		}
	}
	return false
}

// findBrowser looks a browser up in Windows' App Paths registry, then in
// its usual install folders.
func findBrowser(exe string) string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		p, _, err := k.GetStringValue("")
		k.Close()
		if err == nil && exists(p) {
			return p
		}
	}
	dirs := map[string]string{
		"msedge.exe": `Microsoft\Edge\Application`,
		"chrome.exe": `Google\Chrome\Application`,
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			if p := filepath.Join(base, dirs[exe], exe); exists(p) {
				return p
			}
		}
	}
	return ""
}

func exists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func shellExecute(file, params string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	var args *uint16
	if params != "" {
		if args, err = windows.UTF16PtrFromString(params); err != nil {
			return err
		}
	}
	return windows.ShellExecute(0, verb, target, args, nil, windows.SW_SHOWNORMAL)
}
