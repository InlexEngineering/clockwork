package main

import (
	"log"
	"runtime"
	"slices"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Quick entry is an Edge app window too, like Clockwork's own. Edge can't
// open one without a title bar, so Clockwork cuts the window down to the page
// inside it, takes it off the taskbar and keeps it on top. It is minimised
// rather than closed, so that it comes up at once the next time. (Hiding it
// would do too, but then Edge doesn't give its page the keyboard again.)

const (
	quickTitle  = "Quick entry · Clockwork"
	quickWidth  = 680 // of the page, at 100% scaling
	quickHeight = 460
	quickCorner = 14

	// quickOpens is how long to wait for Edge to open the window.
	quickOpens = 15 * time.Second
)

var (
	gdi32                     = windows.NewLazySystemDLL("gdi32.dll")
	procCreateRoundRectRgn    = gdi32.NewProc("CreateRoundRectRgn")
	procFindWindowExW         = user32.NewProc("FindWindowExW")
	procGetCursorPos          = user32.NewProc("GetCursorPos")
	procGetDpiForWindow       = user32.NewProc("GetDpiForWindow")
	procGetForegroundWindow   = user32.NewProc("GetForegroundWindow")
	procGetMonitorInfoW       = user32.NewProc("GetMonitorInfoW")
	procGetShellWindow        = user32.NewProc("GetShellWindow")
	procGetWindowLongPtrW     = user32.NewProc("GetWindowLongPtrW")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procMonitorFromPoint      = user32.NewProc("MonitorFromPoint")
	procSetWindowLongPtrW     = user32.NewProc("SetWindowLongPtrW")
	procSetWindowRgn          = user32.NewProc("SetWindowRgn")
	procShowWindow            = user32.NewProc("ShowWindow")
	procDwmSetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	gwlExStyle                = ^uintptr(19) // -20
	gwlStyle                  = ^uintptr(15) // -16
	quickMu                   sync.Mutex     // guards the two below
	quickWanted, quickMoving  bool
)

const (
	wsExToolWindow   = 0x00000080
	wsExAppWindow    = 0x00040000
	swMinimize       = 6
	wmSysCommand     = 0x0112
	scMinimize       = 0xF020
	wsFrame          = 0x00CD0000 // the title bar, its menu and maximise button, and the sizing border
	dwmNoTransitions = 3
	dwmBackdrop      = 38
	swpNoActivate    = 0x0010
	nearestMonitor   = 2
)

type rect struct{ left, top, right, bottom int32 }

type point struct{ x, y int32 }

func quickWindow() windows.HWND {
	for _, h := range allClockworkWindows() {
		if windowTitle(h) == quickTitle && slices.Contains(browsers, windowExe(h)) {
			return h
		}
	}
	return 0
}

// showQuickWindow shows quick entry, opening it at url the first time. It
// reports false if it couldn't be shown.
func showQuickWindow(url string) bool {
	quickMu.Lock()
	quickWanted = true
	if quickMoving {
		quickMu.Unlock()
		return true // on its way
	}
	quickMoving = true
	quickMu.Unlock()
	defer func() {
		quickMu.Lock()
		quickMoving = false
		quickMu.Unlock()
	}()

	h := quickWindow()
	if h == 0 {
		if !openAppWindow(url) {
			return false
		}
		for end := time.Now().Add(quickOpens); h == 0; h = quickWindow() {
			if time.Now().After(end) {
				log.Print("quick entry didn't open")
				return false
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	dressQuick(h)
	if !quickStillWanted() {
		return true // a double click asked for the Clockwork window instead
	}
	// If it still has the focus from last time, taking it away first makes
	// Edge notice that it comes back.
	if front, _, _ := procGetForegroundWindow.Call(); front == uintptr(h) {
		desktop, _, _ := procGetShellWindow.Call()
		procSetForegroundWindow.Call(desktop)
	}
	procShowWindow.Call(uintptr(h), swRestore)
	placeQuick(h)
	procSetForegroundWindow.Call(uintptr(h))
	// Edge may lay the window out again as it is shown.
	for range 6 {
		time.Sleep(40 * time.Millisecond)
		if !quickStillWanted() {
			tuckAway(h)
			return true
		}
		placeQuick(h)
	}
	return true
}

// dressQuick takes the title bar and the taskbar button off a new quick entry
// window, and leaves it minimised.
func dressQuick(h windows.HWND) {
	if iconic(h) {
		return // done when it was first opened
	}
	style, _, _ := procGetWindowLongPtrW.Call(uintptr(h), gwlExStyle)
	if style&wsExToolWindow != 0 {
		return
	}
	setDwm(h, dwmNoTransitions, 1)
	setDwm(h, dwmBackdrop, 1) // none: it would show where the title bar was
	tuckAway(h)
	procSetWindowLongPtrW.Call(uintptr(h), gwlExStyle, style&^wsExAppWindow|wsExToolWindow)
	style, _, _ = procGetWindowLongPtrW.Call(uintptr(h), gwlStyle)
	procSetWindowLongPtrW.Call(uintptr(h), gwlStyle, style&^wsFrame)
	time.Sleep(100 * time.Millisecond) // for Edge to notice, or its page won't get the keyboard back
}

// tuckAway minimises quick entry. Edge is asked to do it itself, as if its
// minimise button was clicked, so that the window underneath gets the
// keyboard back: Windows doesn't let Clockwork hand it over.
func tuckAway(h windows.HWND) {
	procSendMessageW.Call(uintptr(h), wmSysCommand, scMinimize, 0)
	if !iconic(h) {
		procShowWindow.Call(uintptr(h), swMinimize)
	}
}

func iconic(h windows.HWND) bool {
	r, _, _ := procIsIconic.Call(uintptr(h))
	return r != 0
}

// setDwm sets one of the window's appearance settings. Versions of Windows
// that don't have it ignore it.
func setDwm(h windows.HWND, attr uintptr, value int32) {
	if procDwmSetWindowAttribute.Find() == nil {
		procDwmSetWindowAttribute.Call(uintptr(h), attr, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	}
}

// quickStillWanted is false once quick entry has been closed while opening.
func quickStillWanted() bool {
	quickMu.Lock()
	defer quickMu.Unlock()
	return quickWanted
}

// placeQuick puts quick entry in the upper middle of the screen the mouse is
// on, and cuts off everything around the page.
func placeQuick(h windows.HWND) {
	// GetCursorPos and the rest must agree on what a pixel is; Clockwork's
	// manifest makes them all physical ones.
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	info := struct {
		size          uint32
		monitor, work rect
		flags         uint32
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	mon, _, _ := procMonitorFromPoint.Call(uintptr(uint32(p.x))|uintptr(uint32(p.y))<<32, nearestMonitor)
	if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&info))); r == 0 {
		return
	}
	work := info.work

	// Twice, since moving to a screen with another scaling changes the size.
	for range 2 {
		dpi, _, _ := procGetDpiForWindow.Call(uintptr(h))
		if dpi == 0 {
			dpi = 96
		}
		scale := func(n int32) int32 { return n * int32(dpi) / 96 }
		win, page, ok := quickRects(h)
		if !ok {
			return
		}
		w, ht := scale(quickWidth), scale(quickHeight)
		left := work.left + (work.right-work.left-w)/2
		top := work.top + (work.bottom-work.top-ht)/4
		// The page's edges, measured from the window's, stay as they are.
		x, y := left-(page.left-win.left), top-(page.top-win.top)
		cx := w + (win.right - win.left) - (page.right - page.left)
		cy := ht + (win.bottom - win.top) - (page.bottom - page.top)
		if win != (rect{x, y, x + cx, y + cy}) {
			procSetWindowPos.Call(uintptr(h), hwndTopmost, uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), swpNoActivate)
		} else {
			procSetWindowPos.Call(uintptr(h), hwndTopmost, 0, 0, 0, 0, raiseWithoutFocus)
		}
	}
	win, page, ok := quickRects(h)
	if !ok {
		return
	}
	dpi, _, _ := procGetDpiForWindow.Call(uintptr(h))
	corner := uintptr(quickCorner * 2 * max(dpi, 96) / 96)
	rgn, _, _ := procCreateRoundRectRgn.Call(
		uintptr(page.left-win.left), uintptr(page.top-win.top),
		uintptr(page.right-win.left+1), uintptr(page.bottom-win.top+1), corner, corner)
	procSetWindowRgn.Call(uintptr(h), rgn, 1) // Windows owns rgn now
}

// quickRects finds the window, and the web page inside it, on the screen.
func quickRects(h windows.HWND) (win, page rect, ok bool) {
	class, err := windows.UTF16PtrFromString("Chrome_RenderWidgetHostHWND")
	if err != nil {
		return win, page, false
	}
	child, _, _ := procFindWindowExW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(class)), 0)
	runtime.KeepAlive(class)
	if child == 0 {
		return win, page, false
	}
	a, _, _ := procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&win)))
	b, _, _ := procGetWindowRect.Call(child, uintptr(unsafe.Pointer(&page)))
	return win, page, a != 0 && b != 0 && page.right > page.left && page.bottom > page.top
}

// hideQuickWindow hides quick entry, and reports whether it did. With
// ifBehind it leaves it alone while it is being opened or still has the
// focus.
func hideQuickWindow(ifBehind bool) bool {
	quickMu.Lock()
	if ifBehind && quickMoving {
		quickMu.Unlock()
		return false
	}
	quickWanted = false
	quickMu.Unlock()
	h := quickWindow()
	if h == 0 || iconic(h) {
		return false
	}
	if front, _, _ := procGetForegroundWindow.Call(); ifBehind && front == uintptr(h) {
		return false
	}
	tuckAway(h)
	return true
}

// closeQuickWindow closes quick entry's window for good, as Clockwork stops,
// or as it starts if it crashed before.
func closeQuickWindow() {
	if h := quickWindow(); h != 0 {
		closeWindow(h)
	}
}
