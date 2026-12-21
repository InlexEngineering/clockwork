//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

// installDir is where Clockwork keeps its installed copy: the per-user
// programs folder, so no admin rights are needed.
func installDir() (string, error) {
	p, err := windows.KnownFolderPath(windows.FOLDERID_UserProgramFiles, windows.KF_FLAG_CREATE)
	if err != nil {
		return "", err
	}
	return filepath.Join(p, "Clockwork"), nil
}

// selfInstall makes double-clicking a downloaded clockwork.exe all the
// install a user needs. When the running exe isn't the installed copy, it
// copies itself to %LOCALAPPDATA%\Programs\Clockwork and adds a Start menu
// shortcut (and a desktop one the first time). Running the installed copy
// does nothing. Dev builds never install.
func selfInstall() installResult {
	if version == "dev" || os.Getenv("CLOCKWORK_NO_INSTALL") != "" {
		return installNone
	}
	self, err := os.Executable()
	if err != nil {
		log.Printf("install: %v", err)
		return installFailed
	}
	dir, err := installDir()
	if err != nil {
		log.Printf("install: %v", err)
		return installFailed
	}
	target := filepath.Join(dir, "clockwork.exe")
	if samePath(self, target) {
		return installNone
	}
	_, statErr := os.Stat(target)
	fresh := errors.Is(statErr, os.ErrNotExist)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("install: %v", err)
		return installFailed
	}
	// An older copy that was running has just been asked to quit, and
	// Windows keeps its file locked until it has exited, so retry a little.
	for i := 0; ; i++ {
		err = copyExe(self, target)
		if err == nil || i == 20 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		log.Printf("install: copying to %s: %v", target, err)
		return installFailed
	}

	if err := makeShortcuts(target, fresh); err != nil {
		log.Printf("install: shortcuts: %v", err)
		return installFailed
	}
	log.Printf("installed %s to %s", version, target)
	if fresh {
		return installFresh
	}
	return installUpdated
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 == nil {
		a = ra
	}
	if err2 == nil {
		b = rb
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// copyExe writes src to a temporary file next to dst and then renames it
// over dst, so a half-written exe is never left in place.
func copyExe(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// makeShortcuts adds or refreshes the Start menu shortcut, the Startup
// shortcut that starts Clockwork quietly at sign-in (so it can notice a
// forgotten timer), and the desktop shortcut on a fresh install or if the
// user still has one.
func makeShortcuts(target string, fresh bool) error {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_CREATE)
	if err != nil {
		return err
	}
	if err := writeShortcut(filepath.Join(programs, "Clockwork.lnk"), target, ""); err != nil {
		return err
	}
	if startup, err := windows.KnownFolderPath(windows.FOLDERID_Startup, windows.KF_FLAG_CREATE); err == nil {
		if err := writeShortcut(filepath.Join(startup, "Clockwork.lnk"), target, "-no-browser"); err != nil {
			return err
		}
	}
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return err
	}
	link := filepath.Join(desktop, "Clockwork.lnk")
	if _, err := os.Stat(link); fresh || err == nil {
		return writeShortcut(link, target, "")
	}
	return nil
}

// writeShortcut creates a .lnk file with the Windows Script Host shell
// object, the standard way to make one without an installer.
func writeShortcut(link, target, args string) (err error) {
	// COM state belongs to an OS thread, and Go can move a goroutine between
	// threads at any call, so pin it for the whole COM conversation.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		var oe *ole.OleError
		// S_FALSE (1) means COM was already initialised on this thread.
		if !errors.As(err, &oe) || oe.Code() != 1 {
			return fmt.Errorf("starting COM: %w", err)
		}
	}
	defer ole.CoUninitialize()

	unknown, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return err
	}
	defer unknown.Release()
	shell, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer shell.Release()
	v, err := oleutil.CallMethod(shell, "CreateShortcut", link)
	if err != nil {
		return err
	}
	sc := v.ToIDispatch()
	defer sc.Release()
	for name, val := range map[string]string{
		"TargetPath":       target,
		"Arguments":        args,
		"WorkingDirectory": filepath.Dir(target),
		"Description":      "Track time on your Jira tasks",
		"IconLocation":     target + ",0",
	} {
		if _, err := oleutil.PutProperty(sc, name, val); err != nil {
			return fmt.Errorf("setting %s: %w", name, err)
		}
	}
	_, err = oleutil.CallMethod(sc, "Save")
	return err
}
