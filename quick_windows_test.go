package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestQuickWindowIsCutDownToItsPage(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := browsers
	defer func() { browsers = old }()
	browsers = []string{strings.ToLower(filepath.Base(self))}

	h := browserWindow(t, quickTitle)
	pageIn(t, h)
	if !showQuickWindow("") {
		t.Fatal("quick entry wasn't shown")
	}
	pumpMessages()
	visible := func() bool { return !iconic(h) }
	if !visible() {
		t.Fatal("quick entry isn't visible")
	}
	if style, _, _ := procGetWindowLongPtrW.Call(uintptr(h), gwlExStyle); style&wsExToolWindow == 0 {
		t.Error("quick entry has a taskbar button")
	}

	win, page, ok := quickRects(h)
	if !ok {
		t.Fatal("no page in the window")
	}
	var box rect
	user32.NewProc("GetWindowRgnBox").Call(uintptr(h), uintptr(unsafe.Pointer(&box)))
	want := rect{page.left - win.left, page.top - win.top, page.right - win.left, page.bottom - win.top}
	if near := func(a, b int32) bool { return a-b <= 1 && b-a <= 1 }; !near(box.left, want.left) || !near(box.top, want.top) || !near(box.right, want.right) || !near(box.bottom, want.bottom) {
		t.Errorf("showing %v of the window, the page is %v", box, want)
	}

	if showWindow() {
		t.Error("quick entry was taken for the Clockwork window")
	}
	if !hideQuickWindow(false) || visible() {
		t.Error("quick entry didn't hide")
	}
	if !isWindow(h) {
		t.Error("quick entry should be kept for next time")
	}
	closeWindows()
	pumpMessages()
	if isWindow(h) {
		t.Error("quitting should close quick entry")
	}
}

// pageIn puts a stand-in for Edge's web page in a window, below a title bar.
func pageIn(t *testing.T, parent windows.HWND) {
	t.Helper()
	type wndClass struct {
		style                              uint32
		wndProc                            uintptr
		clsExtra, wndExtra                 int32
		instance, icon, cursor, background uintptr
		menuName, className                *uint16
	}
	class, _ := syscall.UTF16PtrFromString("Chrome_RenderWidgetHostHWND")
	wc := wndClass{wndProc: user32.NewProc("DefWindowProcW").Addr(), className: class}
	user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	const wsChildVisible = 0x50000000
	h, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0,
		wsChildVisible, 5, 32, 60, 50, uintptr(parent), 0, 0, 0)
	if h == 0 {
		t.Fatalf("CreateWindowEx: %v", err)
	}
}
