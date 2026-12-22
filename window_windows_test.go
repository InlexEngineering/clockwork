package main

import "testing"

// Go allows a process 2000 Windows callbacks, ever, and crashes on the next.
// watchWindows looks for windows twice a second, so it must not use up one
// each time.
func TestLookingForWindowsKeepsWorking(t *testing.T) {
	for range 2100 {
		clockworkWindows()
	}
}
