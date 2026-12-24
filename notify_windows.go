package main

import (
	"log"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The systray package has no notifications, so this adds them to its icon:
// Windows shows a tray icon's "balloon" as a normal notification, under
// Clockwork's own name.

var procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
var procCallWindowProcW = user32.NewProc("CallWindowProcW")

const (
	trayClass   = "SystrayClass" // these three are the systray package's
	trayIconID  = 100
	trayMessage = 0x0400 + 1

	nimModify       = 1
	nifInfo         = 0x10
	niifUser        = 0x04 // use balloonIcon
	niifLargeIcon   = 0x20
	niifQuietTime   = 0x80 // not in Windows' quiet hours
	ninBalloonClick = 0x0400 + 5
	gwlWndProc      = ^uintptr(3) // -4
)

// notifyIconData is a NOTIFYICONDATAW.
type notifyIconData struct {
	size             uint32
	wnd              windows.HWND
	id, flags, msg   uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	timeout          uint32
	infoTitle        [64]uint16
	infoFlags        uint32
	guid             windows.GUID
	balloonIcon      uintptr
}

var trayNotice struct {
	sync.Mutex
	wnd     windows.HWND
	next    uintptr // the systray package's window procedure
	clicked func()
}

// trayNoticeProc passes everything on to the systray package, and notices
// clicks on a notification. Go never frees a callback, so there is just one.
var trayNoticeProc = sync.OnceValue(func() uintptr {
	return windows.NewCallback(func(h windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
		trayNotice.Lock()
		next, clicked := trayNotice.next, trayNotice.clicked
		trayNotice.Unlock()
		if msg == trayMessage && lParam == ninBalloonClick && clicked != nil {
			go clicked() // not on the tray's own thread
		}
		r, _, _ := procCallWindowProcW.Call(next, uintptr(h), uintptr(msg), wParam, lParam)
		return r
	})
})

// trayWindow finds the hidden window behind Clockwork's own tray icon.
func trayWindow() windows.HWND {
	class, err := windows.UTF16PtrFromString(trayClass)
	if err != nil {
		return 0
	}
	var h uintptr
	for {
		h, _, _ = procFindWindowExW.Call(0, h, uintptr(unsafe.Pointer(class)), 0)
		if h == 0 {
			return 0
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid); err == nil && int(pid) == os.Getpid() {
			return windows.HWND(h)
		}
	}
}

// showTrayNotice shows a notification from the tray icon, and calls clicked
// if it is clicked. It reports whether Windows took it.
func showTrayNotice(title, body string, clicked func()) bool {
	h := trayWindow()
	if h == 0 {
		return false
	}
	trayNotice.Lock()
	trayNotice.clicked = clicked
	if trayNotice.wnd != h {
		// The lock is held until next is known, as a message can come at once.
		old, _, err := procSetWindowLongPtrW.Call(uintptr(h), gwlWndProc, trayNoticeProc())
		if old != 0 {
			trayNotice.wnd, trayNotice.next = h, old
		} else {
			log.Printf("clicks on reminders won't work: %v", err)
		}
	}
	trayNotice.Unlock()

	d := notifyIconData{wnd: h, id: trayIconID, flags: nifInfo, infoFlags: niifQuietTime}
	d.size = uint32(unsafe.Sizeof(d))
	if big, _ := appIcons(); big != 0 {
		d.balloonIcon = big
		d.infoFlags |= niifUser | niifLargeIcon
	}
	putText(d.infoTitle[:], title)
	putText(d.info[:], body)
	r, _, err := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	if r == 0 {
		log.Printf("showing a notification: %v", err)
	}
	return r != 0
}

// putText copies s into a fixed Windows text field, cut to fit.
func putText(field []uint16, s string) {
	u, err := windows.UTF16FromString(clip(s, len(field)-1))
	if err == nil {
		copy(field, u)
	}
}
