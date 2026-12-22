package main

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Clockwork opens in an Edge (or Chrome) app window, which Windows would
// otherwise group with the browser and show with the browser's logo on the
// taskbar. watchWindows finds Clockwork's windows and gives each one
// Clockwork's own taskbar identity (AppUserModelID) and icon, so they get a
// taskbar button of their own with the clock on it, and pinning one pins
// Clockwork rather than the browser.

// appUserModelID is Clockwork's taskbar identity.
const appUserModelID = "Inlex.Clockwork"

// windowsEvery is how often watchWindows looks for new Clockwork windows.
const windowsEvery = 500 * time.Millisecond

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	shell32                      = windows.NewLazySystemDLL("shell32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procIsIconic                 = user32.NewProc("IsIconic")
	procIsWindow                 = user32.NewProc("IsWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procLoadImageW               = user32.NewProc("LoadImageW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procSendMessageW             = user32.NewProc("SendMessageW")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procShowWindowAsync          = user32.NewProc("ShowWindowAsync")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procSHGetPropertyStoreForWnd = shell32.NewProc("SHGetPropertyStoreForWindow")
)

const (
	wmClose      = 0x0010
	wmSetIcon    = 0x0080
	iconSmall    = 0
	iconBig      = 1
	imageIcon    = 1
	lrShared     = 0x8000
	smCxIcon     = 11
	smCyIcon     = 12
	smCxSmIcon   = 49
	smCySmIcon   = 50
	vtLPWSTR     = 31
	propSetValue = 6 // IPropertyStore vtable slots
	propCommit   = 7
	comRelease   = 2

	swRestore         = 9
	hwndTopmost       = ^uintptr(0)                       // -1
	hwndNoTopmost     = ^uintptr(1)                       // -2
	raiseWithoutFocus = 0x0001 | 0x0002 | 0x0010 | 0x4000 // SWP_NOSIZE | NOMOVE | NOACTIVATE | ASYNCWINDOWPOS
)

// closedTitle is the title of the page left in the window by Quit on
// Settings. Nothing on it works any more.
const closedTitle = "Closed · Clockwork"

// iidPropertyStore is IID_IPropertyStore.
var iidPropertyStore = windows.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}

// propertyKey is a PROPERTYKEY.
type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

// The System.AppUserModel.* property keys.
var appUserModelFmtID = windows.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}

var (
	pkeyRelaunchCommand     = propertyKey{appUserModelFmtID, 2}
	pkeyRelaunchIcon        = propertyKey{appUserModelFmtID, 3}
	pkeyRelaunchDisplayName = propertyKey{appUserModelFmtID, 4}
	pkeyID                  = propertyKey{appUserModelFmtID, 5}
)

// propVariant is a PROPVARIANT holding a string.
type propVariant struct {
	vt       uint16
	reserved [3]uint16
	val      *uint16
	pad      uintptr
}

// comObject is a COM interface pointer's target: its vtable.
type comObject struct{ vtbl *[8]uintptr }

// watchWindows gives Clockwork's windows their own taskbar button and icon,
// for as long as Clockwork runs.
func watchWindows() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	big, small := appIcons()
	done := map[windows.HWND]bool{}
	for range time.Tick(windowsEvery) {
		for h := range done {
			if r, _, _ := procIsWindow.Call(uintptr(h)); r == 0 {
				delete(done, h)
			}
		}
		for _, h := range clockworkWindows() {
			if done[h] {
				continue
			}
			done[h] = true
			setTaskbarIdentity(h, exe)
			if big != 0 {
				procSendMessageW.Call(uintptr(h), wmSetIcon, iconBig, big)
			}
			if small != 0 {
				procSendMessageW.Call(uintptr(h), wmSetIcon, iconSmall, small)
			}
		}
	}
}

// foundWindows collects the windows for clockworkWindows, under its lock.
var foundWindows struct {
	sync.Mutex
	list []windows.HWND
}

// enumWindowsProc is the one callback given to EnumWindows. Go never frees a
// Windows callback, and crashes the process when it makes more than 2000 of
// them, so it must not be made again for each search.
var enumWindowsProc = sync.OnceValue(func() uintptr {
	return windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		if windowClass(h) == "Chrome_WidgetWin_1" && strings.HasSuffix(windowTitle(h), "· Clockwork") {
			foundWindows.list = append(foundWindows.list, h)
		}
		return 1
	})
})

// clockworkWindows lists Clockwork's windows, without quick entry's.
func clockworkWindows() []windows.HWND {
	return slices.DeleteFunc(allClockworkWindows(), func(h windows.HWND) bool { return windowTitle(h) == quickTitle })
}

// allClockworkWindows lists the browser windows showing a Clockwork page.
// Every page's title ends in "· Clockwork".
func allClockworkWindows() []windows.HWND {
	foundWindows.Lock()
	defer foundWindows.Unlock()
	foundWindows.list = nil
	procEnumWindows.Call(enumWindowsProc(), 0)
	return foundWindows.list
}

// showWindow brings the Clockwork window that was used last to the front, and
// reports whether there was one. The page in it catches up by itself (see
// timerState). Windows left behind by an earlier Quit are closed.
func showWindow() bool {
	for _, h := range clockworkWindows() { // front to back
		if !slices.Contains(browsers, windowExe(h)) {
			continue
		}
		if windowTitle(h) == closedTitle {
			closeWindow(h)
			continue
		}
		if r, _, _ := procIsWindowVisible.Call(uintptr(h)); r == 0 {
			continue
		}
		if r, _, _ := procIsIconic.Call(uintptr(h)); r != 0 {
			procShowWindowAsync.Call(uintptr(h), swRestore)
		}
		// Windows lets Clockwork give the window the keyboard after a click
		// on the tray icon or a shortcut. Otherwise (to ask about time away)
		// it may refuse, so put the window on top of the others without it.
		if r, _, _ := procSetForegroundWindow.Call(uintptr(h)); r == 0 {
			procSetWindowPos.Call(uintptr(h), hwndTopmost, 0, 0, 0, 0, raiseWithoutFocus)
			procSetWindowPos.Call(uintptr(h), hwndNoTopmost, 0, 0, 0, 0, raiseWithoutFocus)
		}
		return true
	}
	return false
}

// closeWindows asks Clockwork's windows to close, as if their X was clicked.
// It is for quitting from the tray only: when a newer Clockwork takes over,
// the window stays open and moves to the new copy.
func closeWindows() {
	for _, h := range allClockworkWindows() {
		// Other apps are built on Chromium too, and could have a window whose
		// title ends the same way. Never close one of those.
		if !slices.Contains(browsers, windowExe(h)) {
			continue
		}
		closeWindow(h)
	}
}

func closeWindow(h windows.HWND) {
	if r, _, err := procPostMessageW.Call(uintptr(h), wmClose, 0, 0); r == 0 {
		log.Printf("could not close Clockwork's window: %v", err)
	}
}

// windowExe is the lower case file name of the program a window belongs to,
// or "" if Windows won't say.
func windowExe(h windows.HWND) string {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil {
		return ""
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(p, 0, &buf[0], &n); err != nil {
		return ""
	}
	return strings.ToLower(filepath.Base(windows.UTF16ToString(buf[:n])))
}

func windowClass(h windows.HWND) string {
	buf := make([]uint16, 64)
	n, _, _ := procGetClassNameW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

func windowTitle(h windows.HWND) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

// appIcons loads Clockwork's icon from its own exe, at the big and small
// sizes Windows uses for windows.
func appIcons() (big, small uintptr) {
	var mod windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &mod); err != nil {
		return 0, 0
	}
	name, err := syscall.UTF16PtrFromString("APP")
	if err != nil {
		return 0, 0
	}
	load := func(cx, cy int) uintptr {
		w, _, _ := procGetSystemMetrics.Call(uintptr(cx))
		h, _, _ := procGetSystemMetrics.Call(uintptr(cy))
		icon, _, _ := procLoadImageW.Call(uintptr(mod), uintptr(unsafe.Pointer(name)), imageIcon, w, h, lrShared)
		return icon
	}
	return load(smCxIcon, smCyIcon), load(smCxSmIcon, smCySmIcon)
}

// setTaskbarIdentity gives a window Clockwork's AppUserModelID, and tells the
// taskbar how to relaunch it if it's pinned: run clockwork.exe, with its
// icon and name.
func setTaskbarIdentity(h windows.HWND, exe string) {
	var store *comObject
	r, _, _ := procSHGetPropertyStoreForWnd.Call(uintptr(h), uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store)))
	if r != 0 || store == nil {
		return
	}
	vtbl, this := store.vtbl, uintptr(unsafe.Pointer(store))
	set := func(key propertyKey, value string) {
		s, err := syscall.UTF16PtrFromString(value)
		if err != nil {
			return
		}
		v := propVariant{vt: vtLPWSTR, val: s}
		syscall.SyscallN(vtbl[propSetValue], this, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&v)))
	}
	// The relaunch properties have to be set before the ID.
	set(pkeyRelaunchCommand, `"`+exe+`"`)
	set(pkeyRelaunchIcon, exe+",0")
	set(pkeyRelaunchDisplayName, "Clockwork")
	set(pkeyID, appUserModelID)
	syscall.SyscallN(vtbl[propCommit], this)
	syscall.SyscallN(vtbl[comRelease], this)
}
