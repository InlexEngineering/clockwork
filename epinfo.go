package main

import (
	"net/http"
	"strconv"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
)

// epInfoCacheFor is how long an EP's hover card is kept. "Refresh from
// Jira" clears it.
const epInfoCacheFor = 5 * time.Minute

type epInfoEntry struct {
	info jira.EPInfo
	at   time.Time
}

type epInfoView struct {
	jira.EPInfo
	URL     func(string) string
	Error   string
	DonePct int
	WIPPct  int
}

// handleEPInfo answers the Today page's hover card for one EP with a small
// HTML fragment. EP issues are only read.
func (a *app) handleEPInfo(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n <= 0 {
		http.NotFound(w, r)
		return
	}
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Error(w, "Jira isn't set up", http.StatusServiceUnavailable)
		return
	}
	jc2 := a.newJira(jc)
	view := epInfoView{URL: jc2.URL}

	a.mu.Lock()
	e, ok := a.epInfo[n]
	a.mu.Unlock()
	if ok && a.now().Sub(e.at) < epInfoCacheFor {
		view.EPInfo = e.info
	} else {
		info, err := jc2.EPInfo(n)
		view.EPInfo = info
		if err != nil {
			view.Error = err.Error()
		} else {
			a.mu.Lock()
			if a.epInfo == nil {
				a.epInfo = map[int]epInfoEntry{}
			}
			a.epInfo[n] = epInfoEntry{info: info, at: a.now()}
			a.mu.Unlock()
		}
	}
	if t := view.Total(); t > 0 {
		view.DonePct = view.Done * 100 / t
		view.WIPPct = view.InProgress * 100 / t
	}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, "epinfo", view)
}
