package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timeline"
)

// timelineCacheFor is how long the EPs' dates are kept. Refresh reads them
// again.
const timelineCacheFor = 10 * time.Minute

// timelineColumns are the roadmap columns shown until others are picked.
var timelineColumns = []string{"now", "closing", "next"}

type timelinePage struct {
	Version   string
	View      timeline.View
	Columns   []timeline.Column // every column, shown or not
	Progress  map[int]jira.Delivery
	JiraError string
	JiraURL   func(string) string

	at    string   // the first month, if it was moved
	shown []string // the columns shown, or nil for the usual ones
}

// Shows reports whether a roadmap column is on screen.
func (p timelinePage) Shows(column string) bool {
	shown := p.shown
	if shown == nil {
		shown = timelineColumns
	}
	return slices.Contains(shown, strings.ToLower(column))
}

// Empty reports whether no EP is on screen.
func (p timelinePage) Empty() bool {
	return !slices.ContainsFunc(p.Columns, func(c timeline.Column) bool { return p.Shows(c.Name) })
}

func (p timelinePage) link(months int, at string, shown []string) string {
	q := url.Values{}
	if months != timeline.DefaultMonths {
		q.Set("months", strconv.Itoa(months))
	}
	if at != "" {
		q.Set("at", at)
	}
	if shown != nil {
		q.Set("show", strings.Join(shown, ","))
	}
	if len(q) == 0 {
		return "/team/timeline"
	}
	return "/team/timeline?" + q.Encode()
}

// Prev and Next go half a screen earlier and later.
func (p timelinePage) Prev() string { return p.link(p.View.Months, p.View.Move(-1), p.shown) }
func (p timelinePage) Next() string { return p.link(p.View.Months, p.View.Move(1), p.shown) }

// Now goes back to around today, or is empty if it's already there.
func (p timelinePage) Now() string {
	if p.at == "" {
		return ""
	}
	return p.link(p.View.Months, "", p.shown)
}

// Length shows another number of months, around today.
func (p timelinePage) Length(months int) string { return p.link(months, "", p.shown) }

// Fresh is this page, read from Jira again.
func (p timelinePage) Fresh() string {
	l := p.link(p.View.Months, p.at, p.shown)
	if strings.Contains(l, "?") {
		return l + "&fresh=1"
	}
	return l + "?fresh=1"
}

// Toggle shows a hidden column, or hides a shown one.
func (p timelinePage) Toggle(column string) string {
	shown := []string{}
	for _, c := range p.Columns {
		if p.Shows(c.Name) != (c.Name == column) {
			shown = append(shown, strings.ToLower(c.Name))
		}
	}
	return p.link(p.View.Months, p.at, shown)
}

// handleTimeline shows when each EP starts and is due, from its dates in Jira.
func (a *app) handleTimeline(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	months, _ := strconv.Atoi(q.Get("months"))
	page := timelinePage{Version: version, View: timeline.NewView(months, q.Get("at"), a.now()), JiraURL: a.newJira(jc).URL}
	if q.Get("at") != "" {
		page.at = page.View.From.Format("2006-01")
	}
	if q.Has("show") {
		page.shown = strings.Split(q.Get("show"), ",")
	}
	eps, err := a.epTimeline(jc, q.Get("fresh") != "")
	if err != nil {
		page.JiraError = err.Error()
	}
	page.Columns = timeline.Build(eps, page.View)
	var on []int
	for _, c := range page.Columns {
		if page.Shows(c.Name) {
			for _, row := range c.Rows {
				on = append(on, row.N)
			}
		}
	}
	page.Progress = a.knownDeliveries(on)
	a.render(w, "timeline.html", page)
}

// epTimeline returns the EPs' dates. If Jira can't be read, it returns what
// was known before, with the error.
func (a *app) epTimeline(jc config.Jira, fresh bool) ([]jira.EPDates, error) {
	a.mu.Lock()
	eps, at := a.epDates, a.epDatesAt
	a.mu.Unlock()
	if !fresh && !at.IsZero() && a.now().Sub(at) < timelineCacheFor {
		return eps, nil
	}
	read, err := a.newJira(jc).EPTimeline()
	if err != nil {
		return eps, err
	}
	a.mu.Lock()
	a.epDates, a.epDatesAt = read, a.now()
	a.mu.Unlock()
	return read, nil
}
