//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

// openURL opens url in the default browser (used during development).
func openURL(url string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

// openApp opens url in a browser tab; app windows are Windows only.
func openApp(url string) error { return openURL(url) }
