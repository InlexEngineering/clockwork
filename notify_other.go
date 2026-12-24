//go:build !windows

package main

// showTrayNotice does nothing here: only the Windows build has a tray icon.
func showTrayNotice(title, body string, clicked func()) bool { return false }
