package main

import (
	"fmt"
	"net/http"
	"strings"
)

// timerState sums up what every page shows about the timer: which entry is
// running and since when, and after the "|", the entries waiting for an
// answer about time away. It also changes when Clockwork restarts. Pages
// carry the one they were made with and compare it with /state, so a window
// that is brought back up shows what is going on now.
func (a *app) timerState() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%x", a.started.UnixNano())
	if run, err := a.store.Running(); err == nil && run != nil {
		fmt.Fprintf(&b, "-%d-%d", run.ID, run.Start.Unix())
	}
	b.WriteString("|")
	if es, err := a.store.AwayPending(); err == nil {
		for _, e := range es {
			fmt.Fprintf(&b, "%d-%d,", e.ID, e.AwayFrom.Unix())
		}
	}
	return b.String()
}

func (a *app) handleState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, a.timerState())
}
