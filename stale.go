package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/stale"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// historyDays is how far back the Stale page reads Toggl Desktop. It keeps
// about 8 weeks, so asking for a little more reads all of it.
const historyDays = 70

type stalePage struct {
	Version    string
	Flash      flash
	DBError    string
	JiraError  string
	JiraURL    func(string) string
	Screen     stale.Screen
	DayChoices []int
	Now        time.Time
}

func (a *app) handleStale(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	days := stale.ParseDays(r.URL.Query().Get("days"))
	page := stalePage{Version: version, JiraURL: a.newJira(jc).URL, DayChoices: stale.DayChoices, Now: now}
	page.Screen.Days = days

	a.mu.Lock()
	page.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()

	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		page.JiraError = err.Error()
	}
	snap, err := a.readDB(now.AddDate(0, 0, -historyDays), now)
	if err != nil {
		// Without the history every task would look stale, so show none.
		page.DBError = dbErrorText(err)
		a.render(w, "stale.html", page)
		return
	}
	a.adoptToken(snap.APIToken)
	runningKey := ""
	if snap.Running != nil {
		runningKey = today.KeyOf(snap.Running.Description)
	}
	if err == nil && page.JiraError == "" {
		page.Screen = stale.Build(issues, snap.Entries, runningKey, now, days)
	}
	a.render(w, "stale.html", page)
}

// handleHold moves one of the user's own open tasks to On Hold.
func (a *app) handleHold(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	days := stale.ParseDays(r.FormValue("days"))
	back := "/stale?days=" + url.QueryEscape(strconv.Itoa(days))
	key := r.FormValue("key")

	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		a.setFlash("error", "Couldn't load your Jira tasks: "+err.Error())
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	var task *jira.Issue
	for i := range issues {
		if issues[i].Key == key {
			task = &issues[i]
			break
		}
	}
	if task == nil || task.IsEpic || task.ProjectKey == jira.ProtectedProject {
		a.setFlash("error", key+" isn't one of your open tasks, so it wasn't changed.")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	ok, err := a.newJira(jc).TransitionTo(task.Key, task.ProjectKey, stale.HoldStatus)
	switch {
	case err != nil:
		a.setFlash("error", "Couldn't put "+task.Key+" on hold: "+err.Error())
	case !ok:
		a.setFlash("error", "Jira has no transition to On Hold for "+task.Key+" from "+task.Status+", so it wasn't changed.")
	default:
		a.setFlash("ok", "Put "+task.Key+" on hold.")
		a.cachedIssues(jc, true)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
