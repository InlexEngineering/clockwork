package main

import (
	"log"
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
	jira.Delivery
	URL   func(string) string
	Error string
}

// deliveryCacheFor is how long EPs' delivery progress is kept.
const deliveryCacheFor = time.Minute

type deliveryEntry struct {
	jira.Delivery
	at time.Time // zero once something changed and it should be read again
}

// cachedDeliveries returns the delivery progress of the given EPs, reading
// those that aren't fresh from Jira together. If Jira can't be read, it
// returns what was known before, with the error.
func (a *app) cachedDeliveries(jc jiraAPI, eps []int) (map[int]jira.Delivery, error) {
	a.deliveryMu.Lock() // a second page waits for the first one's answer
	defer a.deliveryMu.Unlock()

	var old []int
	a.mu.Lock()
	for _, ep := range eps {
		if e, ok := a.deliveries[ep]; !ok || a.now().Sub(e.at) >= deliveryCacheFor {
			old = append(old, ep)
		}
	}
	a.mu.Unlock()
	var err error
	if len(old) > 0 {
		var read map[int]jira.Delivery
		read, err = jc.Deliveries(old)
		a.mu.Lock()
		if a.deliveries == nil {
			a.deliveries = map[int]deliveryEntry{}
		}
		for ep, d := range read {
			a.deliveries[ep] = deliveryEntry{Delivery: d, at: a.now()}
		}
		a.mu.Unlock()
	}
	return a.knownDeliveries(eps), err
}

// knownDeliveries returns what is already known of the EPs' progress, however
// old, without asking Jira.
func (a *app) knownDeliveries(eps []int) map[int]jira.Delivery {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[int]jira.Delivery{}
	for _, ep := range eps {
		if e, ok := a.deliveries[ep]; ok {
			out[ep] = e.Delivery
		}
	}
	return out
}

// handleTasksProgress answers with the bars for the EP headings on Tasks,
// which the page asks for once it is showing, so Jira never holds it up.
func (a *app) handleTasksProgress(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Error(w, "Jira isn't set up", http.StatusServiceUnavailable)
		return
	}
	var eps []int
	for _, s := range r.URL.Query()["ep"] {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			eps = append(eps, n)
		}
	}
	bars, err := a.cachedDeliveries(a.newJira(jc), eps)
	if err != nil {
		log.Printf("reading EP progress: %v", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, "epbars", bars)
}

// handleEPInfo answers the hover card on Tasks for one EP with a small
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
	if view.Error == "" {
		d, err := a.cachedDeliveries(jc2, []int{n})
		view.Delivery = d[n]
		if err != nil {
			view.Error = err.Error()
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, "epinfo", view)
}
