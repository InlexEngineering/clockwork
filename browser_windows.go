package main

import "golang.org/x/sys/windows"

// openURL opens url in the default browser with ShellExecute, the normal
// Windows way to open a link. (Launching rundll32 for this is a pattern
// antivirus tools treat as suspicious.)
func openURL(url string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}
