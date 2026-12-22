//go:build !windows

package main

// watchWindows only has work to do on Windows.
func watchWindows() {}

// showWindow only has work to do on Windows: elsewhere a tab is opened.
func showWindow() bool { return false }

// closeWindows only has work to do on Windows.
func closeWindows() {}
