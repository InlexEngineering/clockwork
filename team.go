package main

import (
	"net/http"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/team"
)

// teamCacheFor is how long the Team screen reuses what it read from Jira.
const teamCacheFor = 2 * time.Minute

type teamCache struct {
	week   time.Time
	at     time.Time
	report team.Report
}

type teamPage struct {
	Version   string
	Report    team.Report
	JiraError string
	JiraURL   func(string) string
	Prev      string
	Next      string
	ThisWeek  bool
	Unsent    int
	Flash     flash
}

// handleTeam shows where the team's logged time went in a week, from
// everyone's Jira worklogs.
func (a *app) handleTeam(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	week := review.WeekStart(parseDay(r.URL.Query().Get("week"), now))
	page := teamPage{
		Version:  version,
		JiraURL:  a.newJira(jc).URL,
		Prev:     week.AddDate(0, 0, -7).Format("2006-01-02"),
		ThisWeek: week.Equal(review.WeekStart(now)),
	}
	if !page.ThisWeek {
		page.Next = week.AddDate(0, 0, 7).Format("2006-01-02")
	}
	if un, err := a.store.Unsent(); err == nil {
		page.Unsent = len(un)
	}
	rep, err := a.teamReport(jc, week, r.URL.Query().Get("fresh") != "")
	if err != nil {
		page.JiraError = err.Error()
		page.Report = team.Build(nil, week)
	} else {
		page.Report = rep
	}
	a.mu.Lock()
	page.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()
	a.render(w, "team.html", page)
}

func (a *app) teamReport(jc config.Jira, week time.Time, fresh bool) (team.Report, error) {
	a.mu.Lock()
	c := a.team
	a.mu.Unlock()
	if !fresh && c != nil && c.week.Equal(week) && a.now().Sub(c.at) < teamCacheFor {
		return c.report, nil
	}
	ws, err := a.newJira(jc).TeamWorklogs(week, week.AddDate(0, 0, 7))
	if err != nil {
		return team.Report{}, err
	}
	rep := team.Build(ws, week)
	a.mu.Lock()
	a.team = &teamCache{week: week, at: a.now(), report: rep}
	a.mu.Unlock()
	return rep, nil
}
