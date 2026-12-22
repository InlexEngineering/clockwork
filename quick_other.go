//go:build !windows

package main

// Quick entry only has a window of its own on Windows.
func showQuickWindow(url string) bool    { return false }
func hideQuickWindow(ifBehind bool) bool { return false }
func closeQuickWindow()                  {}
