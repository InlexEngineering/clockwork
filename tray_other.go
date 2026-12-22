//go:build !windows

package main

// runTray waits for the server to stop. Only the Windows build has a tray
// icon.
func runTray(a *app, served <-chan struct{}) { <-served }
