package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/stale"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// historyDays is how far back Clockwork looks for worklogs, so a quiet task
// can say when it was last worked on.
const historyDays = 90

// keepFor is how long "Keep" hides a quiet task.
const keepFor = 30 * 24 * time.Hour

// worklogCacheFor is how long the user's last worklogs are reused. The
// Tasks tab shows the quiet count on every load, so this keeps it to one
// Jira search every couple of minutes.
const worklogCacheFor = 2 * time.Minute

// Bulk actions on quiet tasks.
const (
	quietHold     = "hold"
	quietDone     = "done"
	quietUnassign = "unassign"
	quietKeep     = "keep"
)

func keepName(key string) string { return "keep:" + key }

// lastWorked is when each task last had time logged, from the user's Jira
// worklogs and Clockwork's own log, cached briefly.
func (a *app) lastWorked(jc config.Jira, from time.Time, force bool) (map[string]time.Time, error) {
	now := a.now()
	a.mu.Lock()
	if !force && a.worked != nil && now.Sub(a.workedAt) < worklogCacheFor {
		m := a.worked
		a.mu.Unlock()
		return m, nil
	}
	a.mu.Unlock()
	worklogs, err := a.newJira(jc).MyLastWorklogs(from)
	if err != nil {
		return nil, fmt.Errorf("couldn't read your Jira worklogs: %v", err)
	}
	local, err := a.store.LastTracked(from, now)
	if err != nil {
		return nil, fmt.Errorf("couldn't read Clockwork's time log: %v", err)
	}
	m := stale.Merge(worklogs, local)
	a.mu.Lock()
	a.worked, a.workedAt = m, now
	a.mu.Unlock()
	return m, nil
}

// quietScreen lists the user's quiet tasks: In Progress, older than days, and with
// no time logged in that time. Tasks the user chose to keep are left out
// until their keep runs out.
func (a *app) quietScreen(jc config.Jira, issues []jira.Issue, days int) (stale.Screen, int, error) {
	now := a.now()
	from := startOfDay(now.AddDate(0, 0, -historyDays))
	// Without the history every task would look quiet, so show none if it
	// can't be read.
	last, err := a.lastWorked(jc, from, false)
	if err != nil {
		return stale.Screen{Days: days}, 0, err
	}
	runningKey := ""
	if run, _ := a.store.Running(); run != nil {
		runningKey = run.Key
	}
	var open []jira.Issue
	kept := 0
	for _, is := range issues {
		if !stale.Quietable(is) {
			continue
		}
		if until, _ := a.store.MetaTime(keepName(is.Key)); until.After(now) {
			kept++
			continue
		}
		open = append(open, is)
	}
	return stale.Build(open, last, from, runningKey, now, days), kept, nil
}

// --- Tasks: the board ---------------------------------------------------------

// groupCookie is set by the page to "space" while Tasks is grouped by Jira
// space. An EP can have tasks in several spaces, so unlike the other groupings
// the server has to divide the list.
const groupCookie = "clockwork_group"

type tasksPage struct {
	Progress  map[int]jira.Delivery // by EP number, what is known without asking Jira
	Version   string
	Screen    today.Screen
	Flash     flash
	JiraURL   func(string) string
	JiraError string
	HasEmpty  bool
	Statuses  []string // statuses present, for the filter
	Roadmaps  []string // EP roadmap columns present, for the filter
	BySpace   bool     // the groups are divided by Jira space
	Quiet     int      // quiet tasks, for the banner
	QuietDays int
	Open      int // open tasks on the board
	Planned   int // tasks in the user's week
	Tab       string
	// Who is whose tasks are listed: "" for the user's own, whoNobody,
	// whoEveryone, or a teammate's Jira account id.
	Who         string
	WhoName     string
	WhoIsPerson bool
}

func (a *app) handleTasks(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	page := tasksPage{Version: version, JiraURL: a.newJira(jc).URL, QuietDays: stale.DefaultDays, Tab: "all"}
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		page.JiraError = err.Error()
	}
	issues := mine
	if who := r.URL.Query().Get("who"); who != "" && err == nil && who != myID(mine) {
		page.Who, page.Tab = who, "team"
		team, err := a.cachedTeamOpen(jc)
		if err != nil {
			page.JiraError = err.Error()
		}
		issues, page.WhoName = assignedTo(team, who)
		page.WhoIsPerson = who != whoNobody && who != whoEveryone
	}
	entries, err := a.store.Entries(startOfDay(now), now.Add(time.Second))
	if err != nil {
		page.Flash = flash{Kind: "error", Text: "Couldn't read Clockwork's time log: " + err.Error()}
	}
	a.mu.Lock()
	if f := a.flash; f.Text != "" {
		page.Flash = f
	}
	a.flash = flash{}
	a.mu.Unlock()

	page.Screen = today.Build(issues, entries, now)
	page.Roadmaps = today.ApplyRoadmap(&page.Screen, a.cachedRoadmap(jc, false))
	seen := map[string]bool{}
	var eps []int
	for _, g := range page.Screen.Groups {
		if g.EP != 0 {
			eps = append(eps, g.EP)
		}
		if len(g.Tasks) == 0 {
			page.HasEmpty = true
		}
		for _, t := range g.Tasks {
			if !t.Standing() {
				page.Open++
			}
			if !seen[t.Status] {
				seen[t.Status] = true
				page.Statuses = append(page.Statuses, t.Status)
			}
		}
	}
	if c, err := r.Cookie(groupCookie); err == nil && c.Value == "space" {
		page.BySpace = true
		today.SplitBySpace(&page.Screen)
		page.HasEmpty = slices.ContainsFunc(page.Screen.Groups, func(g today.Group) bool { return len(g.Tasks) == 0 })
	}
	today.SortStatuses(page.Statuses)
	page.Progress = a.knownDeliveries(eps)
	if page.JiraError == "" {
		if q, _, err := a.quietScreen(jc, mine, stale.DefaultDays); err == nil {
			page.Quiet = len(q.Items)
		}
		page.Planned = len(a.plannedNow(jc).Tasks)
	}
	a.render(w, "tasks.html", page)
}

// --- Tasks: gone quiet ----------------------------------------------------------

type quietPage struct {
	Version    string
	Flash      flash
	JiraError  string
	JiraURL    func(string) string
	Screen     stale.Screen
	Kept       int
	DayChoices []int
	Now        time.Time
	Open       int
	Quiet      int
	Planned    int
	Tab        string
}

func (a *app) handleQuiet(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	days := stale.ParseDays(r.URL.Query().Get("days"))
	page := quietPage{Version: version, JiraURL: a.newJira(jc).URL, DayChoices: stale.DayChoices, Now: now, Tab: "quiet"}
	page.Screen.Days = days

	a.mu.Lock()
	page.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()

	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		page.JiraError = "Couldn't load your Jira tasks: " + err.Error()
		a.render(w, "stale.html", page)
		return
	}
	page.Open = openCount(issues)
	page.Planned = len(a.plannedNow(jc).Tasks)
	page.Screen, page.Kept, err = a.quietScreen(jc, issues, days)
	if err != nil {
		page.JiraError = strings.ToUpper(err.Error()[:1]) + err.Error()[1:]
	}
	page.Quiet = len(page.Screen.Items)
	a.render(w, "stale.html", page)
}

// handleQuietApply puts the ticked quiet tasks on hold, marks them done,
// unassigns them, or keeps them off the list for a while.
func (a *app) handleQuietApply(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	days := stale.ParseDays(r.PostForm.Get("days"))
	back := "/tasks/quiet?days=" + url.QueryEscape(strconv.Itoa(days))
	defer http.Redirect(w, r, back, http.StatusSeeOther)
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	do := r.PostForm.Get("do")
	keys := r.PostForm["key"]
	if len(keys) == 0 {
		a.setFlash("error", "Tick the tasks to change first.")
		return
	}
	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		a.setFlash("error", "Couldn't load your Jira tasks: "+err.Error())
		return
	}
	mine := map[string]jira.Issue{}
	for _, is := range issues {
		if !is.IsEpic && !is.Standing() && is.ProjectKey != jira.ProtectedProject {
			mine[is.Key] = is
		}
	}
	jcl := a.newJira(jc)
	var done, failed []string
	for _, key := range keys {
		task, ok := mine[key]
		if !ok {
			failed = append(failed, key+" isn't one of your open tasks, so it wasn't changed")
			continue
		}
		switch do {
		case quietKeep:
			if err := a.store.SetMetaTime(keepName(key), a.now().Add(keepFor)); err != nil {
				failed = append(failed, "couldn't keep "+key+": "+err.Error())
				continue
			}
		case quietUnassign:
			if err := jcl.Unassign(key); err != nil {
				failed = append(failed, "couldn't unassign "+key+": "+err.Error())
				continue
			}
		case quietHold, quietDone:
			status := stale.HoldStatus
			if do == quietDone {
				status = "Done"
			}
			ok, err := jcl.TransitionTo(task.Key, task.ProjectKey, status)
			switch {
			case err != nil:
				failed = append(failed, "couldn't move "+key+" to "+status+": "+err.Error())
				continue
			case !ok:
				failed = append(failed, "Jira has no transition to "+status+" for "+key+" from "+task.Status)
				continue
			}
		default:
			a.setFlash("error", "Pick what to do with the ticked tasks.")
			return
		}
		done = append(done, key)
	}
	verb := map[string]string{
		quietKeep:     "Kept %s off this list for 30 days.",
		quietUnassign: "Unassigned %s.",
		quietHold:     "Put %s on hold.",
		quietDone:     "Marked %s done.",
	}[do]
	msg, kind := "", "ok"
	if len(done) > 0 {
		msg = fmt.Sprintf(verb, keyList(done))
	}
	if len(failed) > 0 {
		kind = "error"
		msg = strings.TrimSpace(msg + " " + strings.ToUpper(failed[0][:1]) + strings.Join(failed, "; ")[1:] + ".")
	}
	if do != quietKeep && len(done) > 0 {
		a.cachedIssues(jc, true)
	}
	a.setFlash(kind, msg)
}

// keyList is "ENG-1", "ENG-1 and ENG-2", or "ENG-1, ENG-2 and ENG-3".
func keyList(keys []string) string {
	switch len(keys) {
	case 0:
		return ""
	case 1:
		return keys[0]
	}
	return strings.Join(keys[:len(keys)-1], ", ") + " and " + keys[len(keys)-1]
}

// handleStatus moves one of the user's own tasks to In Progress, On Hold or
// Done: the wrap-up buttons on Today.
func (a *app) handleStatus(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/#wrap", http.StatusSeeOther)
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	key, status := r.FormValue("key"), r.FormValue("status")
	valid := false
	for _, s := range today.WrapStatuses {
		valid = valid || s == status
	}
	if !valid {
		a.setFlash("error", "Pick In Progress, On Hold or Done.")
		return
	}
	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		a.setFlash("error", "Couldn't load your Jira tasks: "+err.Error())
		return
	}
	var task *jira.Issue
	for i := range issues {
		if issues[i].Key == key {
			task = &issues[i]
		}
	}
	if task == nil || task.IsEpic || task.Standing() || task.ProjectKey == jira.ProtectedProject {
		a.setFlash("error", key+" isn't one of your open tasks, so it wasn't changed.")
		return
	}
	ok, err := a.newJira(jc).TransitionTo(task.Key, task.ProjectKey, status)
	switch {
	case err != nil:
		a.setFlash("error", "Couldn't move "+key+" to "+status+": "+err.Error())
	case !ok:
		a.setFlash("error", "Jira has no transition to "+status+" for "+key+" from "+task.Status+", so it wasn't changed.")
	default:
		a.setFlash("ok", "Moved "+key+" from "+task.Status+" to "+status+".")
		a.cachedIssues(jc, true)
	}
}
