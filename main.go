// Clockwork is a small local web app for Inlex engineers: start timers on
// your Jira tasks during the day, with the time logged on each task as a
// Jira worklog, review the day at the end of it, and park tasks that have
// gone stale.
//
// It runs on the user's own PC, serves a page on localhost, and keeps every
// credential in the backend.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

// version is set at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	port := flag.Int("port", 7420, "port to serve on (localhost only)")
	noBrowser := flag.Bool("no-browser", false, "don't open the browser on start")
	flag.BoolVar(&inTab, "tab", false, "open in a normal browser tab instead of an app window")
	flag.Parse()

	setupLog()
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	url := fmt.Sprintf("http://localhost:%d/", *port)

	ln := listenOrTakeOver(addr, *port)
	if ln == nil {
		if !*noBrowser {
			openBrowser(url)
		}
		return
	}

	dir, err := config.Dir()
	if err != nil {
		log.Fatal(err)
	}
	app, err := newApp(*port, timelog.DefaultPath(dir))
	if err != nil {
		log.Fatal(err)
	}
	// Double-clicking a downloaded exe installs (or updates) Clockwork.
	if kind, text := installMessage(selfInstall()); text != "" {
		app.setFlash(kind, text)
	}
	closeQuickWindow()
	go watchWindows()
	go app.watchForUpdates()
	go app.watchActivity()
	go app.retryWorklogs()
	srv := &http.Server{Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	app.shutdown = func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		<-sig
		app.shutdown()
	}()

	log.Printf("Clockwork %s serving %s", version, url)
	if !*noBrowser {
		openBrowser(url)
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()
	// The tray icon stays until the server stops: Quit in the tray menu or on
	// Settings, or a newer Clockwork taking over.
	runTray(app, served)
	closeQuickWindow()
	// Without this line, a log that just ends means Clockwork was killed.
	log.Printf("Clockwork %s stopped", version)
}

// setupLog writes the log to ~/.inlex/clockwork/clockwork.log as well as
// stderr, since the Windows build has no console window. If Clockwork
// crashes, Go's report of why goes there too.
func setupLog() {
	dir, err := config.Dir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "clockwork")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "clockwork.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(f, optionalWriter{os.Stderr}))
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Printf("crashes won't be logged: %v", err)
	}
}

// optionalWriter ignores errors from w. Started from a shortcut, the Windows
// build has no stderr to write to, and io.MultiWriter gives up at the first
// writer that fails.
type optionalWriter struct{ w io.Writer }

func (o optionalWriter) Write(p []byte) (int, error) {
	_, _ = o.w.Write(p)
	return len(p), nil
}

// inTab opens Clockwork in a browser tab instead of its own window.
var inTab bool

// opening is when a Clockwork window was last opened. A new window takes a
// moment to appear, and until then showWindow can't find it.
var opening struct {
	sync.Mutex
	at time.Time
}

const openingTakes = 3 * time.Second

// openBrowser brings the Clockwork window up, opening one at url if there
// isn't one yet.
func openBrowser(url string) {
	opening.Lock()
	defer opening.Unlock()
	if !inTab {
		if showWindow() || time.Since(opening.at) < openingTakes {
			return
		}
		opening.at = time.Now()
	}
	open := openApp
	if inTab {
		open = openURL
	}
	if err := open(url); err != nil {
		log.Printf("could not open the browser: %v (open %s yourself)", err, url)
	}
}
