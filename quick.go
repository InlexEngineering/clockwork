package main

import (
	"net/http"
	"time"
)

// Quick entry is the "What are you working on?" box in a small floating
// window of its own, opened by clicking the tray icon while nothing is
// running. It closes when you click somewhere else.

const (
	// doubleClick is the longest time between the clicks of a double click:
	// Windows' default.
	doubleClick = 500 * time.Millisecond
	// quickJustClosed is how soon after quick entry closes a click on the
	// tray icon counts as the click that closed it.
	quickJustClosed = 400 * time.Millisecond
)

// quickEntry is what the tray icon needs to know between clicks. The app's
// mu guards it.
type quickEntry struct {
	tapped time.Time // the last click on the tray icon
	closed time.Time // when quick entry was last closed
}

// trayTapped handles a click on the tray icon. With a timer running, or
// something to answer first, it brings the Clockwork window up; otherwise it
// opens quick entry, or closes it if it's open. A double click always brings
// the window up.
func (a *app) trayTapped() {
	now := a.now()
	a.mu.Lock()
	double := now.Sub(a.quick.tapped) < doubleClick
	closing := now.Sub(a.quick.closed) < quickJustClosed
	a.quick.tapped = now
	if double {
		a.quick.tapped = time.Time{} // a third click starts again
	}
	a.mu.Unlock()

	switch {
	case double, a.runningTimer() != nil, len(a.awayViews()) > 0, !jiraReady():
		a.hideQuick(false)
		a.openPage("/")
	case closing:
		// Clicking the icon took the focus from quick entry, which closed it.
	default:
		a.showQuick()
	}
}

type quickPage struct {
	Flash flash
	Done  bool // a timer was just started: say so, then close
}

func (a *app) handleQuick(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	p := quickPage{Flash: a.flash}
	a.flash = flash{}
	a.mu.Unlock()
	p.Done = p.Flash.Kind == "ok" && a.runningTimer() != nil
	a.render(w, "quick.html", p)
}

// handleQuickClose hides quick entry, and answers "closed" if it did. The
// page asks for it on Escape, once a timer has started, when Open Clockwork
// is clicked ("open"), and when it loses the focus ("blur").
func (a *app) handleQuickClose(w http.ResponseWriter, r *http.Request) {
	why := r.FormValue("why")
	if !a.hideQuick(why == "blur") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a.mu.Lock()
	a.quick.closed = a.now()
	a.mu.Unlock()
	if why == "open" {
		a.openPage("/")
	}
	_, _ = w.Write([]byte("closed"))
}
