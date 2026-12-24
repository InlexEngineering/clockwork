package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Notifications are shown by the browser (Edge) when the user has allowed it
// and a Clockwork window is open, minimised or not. Each page keeps a stream
// open to hear about them, and web/static/sw.js handles the clicks. When no
// page shows one in time, Clockwork's tray icon does.

// noticeTakes is how long a page has to show a notification before the tray
// icon does it instead. app.js ignores ones that are older.
const noticeTakes = 5 * time.Second

// goTakes is how long a click on a notification may take to get a page there.
const goTakes = 5 * time.Second

// notice is one notification.
type notice struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"` // see noticePages
	Title string `json:"title"`
	Body  string `json:"body"`
	At    int64  `json:"at"` // when it was sent, in Unix milliseconds
	Go    string `json:"go"` // set instead of the rest: a page to go to
}

// noticePages is where a click on each kind of notification leads.
var noticePages = map[string]string{
	"none":   "/",
	"long":   "/",
	"day":    "/calendar",
	"update": "/setup",
	"test":   "/setup",
}

// noticeStream is one open page.
type noticeStream struct {
	shows bool // the browser may show notifications
	out   chan notice
}

// notify shows a notification, and reports how: "browser", "tray" or "".
func (a *app) notify(n notice) string {
	a.noticeMu.Lock()
	a.lastNotice++
	n.ID, n.At = a.lastNotice, time.Now().UnixMilli()
	shown := make(chan struct{})
	a.noticeID, a.noticeShown = n.ID, shown
	sent := a.toPage(n, true)
	a.noticeMu.Unlock()

	if sent {
		select {
		case <-shown:
			log.Printf("reminder shown by the browser: %s", n.Title)
			return "browser"
		case <-time.After(a.noticeWait):
		}
	}
	if a.trayNotify(n) {
		log.Printf("reminder shown by the tray icon: %s", n.Title)
		return "tray"
	}
	log.Printf("reminder couldn't be shown: %s", n.Title)
	return ""
}

// toPage sends to the page opened last, of those whose browser may show
// notifications if shows is set. a.noticeMu must be held.
func (a *app) toPage(n notice, shows bool) bool {
	for i := len(a.streams) - 1; i >= 0; i-- {
		if s := a.streams[i]; s.shows || !shows {
			select {
			case s.out <- n:
				return true
			default: // stuck
			}
		}
	}
	return false
}

// handleNoticeStream tells a page about notifications for as long as it is
// open, as server-sent events. Unlike a timer in the page, the browser
// doesn't slow these down while the window is minimised.
func (a *app) handleNoticeStream(w http.ResponseWriter, r *http.Request) {
	s := &noticeStream{shows: r.FormValue("shows") == "1", out: make(chan notice, 4)}
	a.noticeMu.Lock()
	a.streams = append(a.streams, s)
	// A window that was minimised may load its page again as it comes up,
	// and miss being told where to go.
	if a.goTo != "" {
		if a.goTo != r.FormValue("at") && time.Now().Before(a.goBy) {
			s.out <- notice{Go: a.goTo}
		} else {
			a.goTo = ""
		}
	}
	a.noticeMu.Unlock()
	defer func() {
		a.noticeMu.Lock()
		a.streams = slices.DeleteFunc(a.streams, func(o *noticeStream) bool { return o == s })
		a.noticeMu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	flush := http.NewResponseController(w)
	fmt.Fprint(w, ": hello\n\n")
	if flush.Flush() != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case n := <-s.out:
			b, _ := json.Marshal(n)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if flush.Flush() != nil {
				return
			}
		}
	}
}

// handleNoticeShown is the page saying that the browser took a notification.
func (a *app) handleNoticeShown(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	a.noticeMu.Lock()
	if a.noticeShown != nil && id == a.noticeID {
		close(a.noticeShown)
		a.noticeShown = nil
	}
	a.noticeMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// handleNoticeOpen is a click on a notification shown by the browser.
func (a *app) handleNoticeOpen(w http.ResponseWriter, r *http.Request) {
	a.openNotice(r.FormValue("kind"))
	w.WriteHeader(http.StatusNoContent)
}

// openNotice brings the Clockwork window up at what a notification is about.
// A page with something half typed in it stays where it is.
func (a *app) openNotice(kind string) {
	path, ok := noticePages[kind]
	if !ok {
		path = "/"
	}
	a.noticeMu.Lock()
	a.goTo, a.goBy = path, time.Now().Add(goTakes)
	a.toPage(notice{Go: path}, false)
	a.noticeMu.Unlock()
	a.openPage(path)
}

// handleNoticeTest shows a notification from Settings, to see that it works.
func (a *app) handleNoticeTest(w http.ResponseWriter, r *http.Request) {
	const missing = " If you don't see it, check that Windows isn't set to Do not disturb and that notifications are on for "
	switch a.notify(notice{Kind: "test", Title: "Clockwork reminders work", Body: "This is what a reminder looks like."}) {
	case "browser":
		a.setFlash("ok", "Your browser is showing a test reminder."+missing+"it.")
	case "tray":
		a.setFlash("ok", "Clockwork's tray icon is showing a test reminder."+missing+"Clockwork.")
	default:
		a.setFlash("error", "The test reminder couldn't be shown.")
	}
	http.Redirect(w, r, "/setup", http.StatusSeeOther)
}

// handleServiceWorker serves sw.js from the top, so that it covers every page.
func (a *app) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, webFS, "web/static/sw.js")
}
