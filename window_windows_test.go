package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Go allows a process 2000 Windows callbacks, ever, and crashes on the next.
// watchWindows looks for windows twice a second, so it must not use up one
// each time.
func TestLookingForWindowsKeepsWorking(t *testing.T) {
	for range 2100 {
		clockworkWindows()
	}
}

func TestCloseWindowsClosesOnlyClockworksBrowserWindows(t *testing.T) {
	runtime.LockOSThread() // a window belongs to the thread that made it
	defer runtime.UnlockOSThread()

	page := browserWindow(t, "Today · Clockwork")
	other := browserWindow(t, "Clockwork - Search")

	// This test's exe isn't a browser, so its windows are another app's.
	closeWindows()
	pumpMessages()
	if !isWindow(page) {
		t.Fatal("closed another app's window")
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := browsers
	defer func() { browsers = old }()
	browsers = append(slices.Clone(old), strings.ToLower(filepath.Base(self)))

	closeWindows()
	pumpMessages()
	if isWindow(page) {
		t.Error("Clockwork's window is still open")
	}
	if !isWindow(other) {
		t.Error("closed a browser window that isn't Clockwork's")
	}
}

func TestShowWindowReusesTheOpenWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := browsers
	defer func() { browsers = old }()
	browsers = []string{strings.ToLower(filepath.Base(self))}

	if showWindow() {
		t.Fatal("found a window before there was one")
	}
	closed := browserWindow(t, closedTitle)
	show(closed, swShow)
	if showWindow() {
		t.Error("brought up the page left by an earlier Quit")
	}
	pumpMessages()
	if isWindow(closed) {
		t.Error("the page left by an earlier Quit is still open")
	}

	page := browserWindow(t, "Calendar · Clockwork")
	show(page, swMinimize)
	if !showWindow() {
		t.Fatal("didn't find the open window")
	}
	pumpMessages()
	if r, _, _ := procIsIconic.Call(uintptr(page)); r != 0 {
		t.Error("the window is still minimised")
	}

	browsers = []string{"msedge.exe"}
	if showWindow() {
		t.Error("brought up another app's window")
	}
}

const (
	swShow     = 5
	swMinimize = 6
)

func show(h windows.HWND, how uintptr) {
	user32.NewProc("ShowWindow").Call(uintptr(h), how)
	pumpMessages()
}

// browserWindow makes a window with the class Edge and Chrome use.
func browserWindow(t *testing.T, title string) windows.HWND {
	t.Helper()
	type wndClass struct {
		style                              uint32
		wndProc                            uintptr
		clsExtra, wndExtra                 int32
		instance, icon, cursor, background uintptr
		menuName, className                *uint16
	}
	class, _ := syscall.UTF16PtrFromString("Chrome_WidgetWin_1")
	name, _ := syscall.UTF16PtrFromString(title)
	wc := wndClass{wndProc: user32.NewProc("DefWindowProcW").Addr(), className: class}
	user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc))) // fails harmlessly the second time
	h, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)),
		0, 0, 0, 100, 100, 0, 0, 0, 0)
	if h == 0 {
		t.Fatalf("CreateWindowEx: %v", err)
	}
	t.Cleanup(func() { user32.NewProc("DestroyWindow").Call(h) })
	return windows.HWND(h)
}

func isWindow(h windows.HWND) bool {
	r, _, _ := procIsWindow.Call(uintptr(h))
	return r != 0
}

// pumpMessages handles the messages waiting for this thread's windows.
func pumpMessages() {
	var msg [64]byte // bigger than a MSG
	peek, dispatch := user32.NewProc("PeekMessageW"), user32.NewProc("DispatchMessageW")
	for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for {
			r, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1)
			if r == 0 {
				break
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg[0])))
		}
	}
}
