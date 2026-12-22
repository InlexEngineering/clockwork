package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/stale"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// Week plans: the tasks each person means to work on in a week, most
// important first. They're kept in Jira (see jira.PlanIssue), so everyone's
// Clockwork can show the whole team's.

const (
	planCacheFor = 30 * time.Second
	planMax      = 50 // tasks in one person's week
	suggestMax   = 5  // tasks suggested under each heading
	findMax      = 12 // search results
)

type plansEntry struct {
	at    time.Time
	plans []jira.WeekPlan
}

// weekPlans returns everyone's plans for a week, cached briefly.
func (a *app) weekPlans(jc config.Jira, week time.Time, fresh bool) ([]jira.WeekPlan, error) {
	id := week.Format("2006-01-02")
	a.mu.Lock()
	c, ok := a.plans[id]
	a.mu.Unlock()
	if ok && !fresh && a.now().Sub(c.at) < planCacheFor {
		return c.plans, nil
	}
	plans, err := a.newJira(jc).WeekPlans(week)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the week plans from Jira: %w", err)
	}
	a.keepPlans(id, plans)
	return plans, nil
}

func (a *app) keepPlans(id string, plans []jira.WeekPlan) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.plans == nil {
		a.plans = map[string]plansEntry{}
	}
	a.plans[id] = plansEntry{at: a.now(), plans: plans}
}

// whoAmI is the user's Jira account, as a plan with no tasks in it.
func (a *app) whoAmI(jc config.Jira) (jira.WeekPlan, error) {
	a.mu.Lock()
	me := a.me
	a.mu.Unlock()
	if me.AccountID != "" {
		return me, nil
	}
	id, name, err := a.newJira(jc).Me()
	if err != nil {
		return me, err
	}
	me = jira.WeekPlan{AccountID: id, Name: name}
	a.mu.Lock()
	a.me = me
	a.mu.Unlock()
	return me, nil
}

func planOf(plans []jira.WeekPlan, accountID string) []string {
	for _, p := range plans {
		if p.AccountID == accountID {
			return p.Tasks
		}
	}
	return nil
}

// myPlan returns the keys of the tasks in the user's own plan for a week.
func (a *app) myPlan(jc config.Jira, week time.Time) ([]string, error) {
	me, err := a.whoAmI(jc)
	if err != nil {
		return nil, err
	}
	plans, err := a.weekPlans(jc, week, false)
	if err != nil {
		return nil, err
	}
	return planOf(plans, me.AccountID), nil
}

// plannedNow is this week's plan, for pages that can do without it.
func (a *app) plannedNow(jc config.Jira) []string {
	keys, err := a.myPlan(jc, review.WeekStart(a.now()))
	if err != nil {
		log.Print(err)
	}
	return keys
}

// canPlan reports whether a week's plan can still be changed: this week's
// and next week's can.
func (a *app) canPlan(week time.Time) bool {
	this := review.WeekStart(a.now())
	return week.Equal(this) || week.Equal(this.AddDate(0, 0, 7))
}

// changePlan replaces the user's plan for a week with what change makes of
// it. It starts from what's in Jira now, not from the cache.
func (a *app) changePlan(jc config.Jira, week time.Time, change func([]string) []string) error {
	if !a.canPlan(week) {
		return errors.New("only this week and next week can be planned")
	}
	a.planMu.Lock()
	defer a.planMu.Unlock()
	me, err := a.whoAmI(jc)
	if err != nil {
		return err
	}
	plans, err := a.weekPlans(jc, week, true)
	if err != nil {
		return err
	}
	var keys []string
	for _, k := range change(slices.Clone(planOf(plans, me.AccountID))) {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if len(keys) > planMax {
		return fmt.Errorf("a week can hold %d tasks", planMax)
	}
	me.Tasks = keys
	if err := a.newJira(jc).SaveWeekPlan(week, me); err != nil {
		return err
	}
	kept := []jira.WeekPlan{me}
	for _, p := range plans {
		if p.AccountID != me.AccountID {
			kept = append(kept, p)
		}
	}
	a.keepPlans(week.Format("2006-01-02"), kept)
	return nil
}

// parseWeek reads a week from its Monday, or any day in it. Anything else,
// or a week too far ahead to plan, is this week.
func parseWeek(s string, now time.Time) time.Time {
	this := review.WeekStart(now)
	t, err := time.ParseInLocation("2006-01-02", s, now.Location())
	if err != nil || review.WeekStart(t).After(this.AddDate(0, 0, 7)) {
		return this
	}
	return review.WeekStart(t)
}

// issuesFor looks up tasks by key, reading from Jira only those not already
// known. A task Jira doesn't return is left out.
func (a *app) issuesFor(jc config.Jira, keys []string, known []jira.Issue) (map[string]jira.Issue, error) {
	out := map[string]jira.Issue{}
	for _, is := range known {
		if slices.Contains(keys, is.Key) {
			out[is.Key] = is
		}
	}
	var missing []string
	for _, k := range keys {
		if _, ok := out[k]; !ok && !slices.Contains(missing, k) {
			missing = append(missing, k)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	found, err := a.newJira(jc).IssuesByKey(missing)
	for _, is := range found {
		if slices.Contains(missing, is.Key) {
			out[is.Key] = is
		}
	}
	return out, err
}

// weekTask is a task in a plan, or suggested for one.
type weekTask struct {
	jira.Issue
	N       int    // its place among the tasks still to do
	Context string // its EP or epic
	Tracked time.Duration
	Running bool
	Done    bool
	Note    string
}

// weekTasks turns a plan into rows: the tasks still to do in order, then
// the finished ones.
func weekTasks(keys []string, issues map[string]jira.Issue) (rows []weekTask, done int) {
	var finished []weekTask
	for _, k := range keys {
		is, ok := issues[k]
		if !ok {
			is = jira.Issue{Key: k, Summary: "Not found in Jira"}
		}
		t := weekTask{Issue: is, Context: today.Context(is), Done: is.StatusCategory == "done"}
		if t.Done {
			finished = append(finished, t)
			continue
		}
		t.N = len(rows) + 1
		rows = append(rows, t)
	}
	return append(rows, finished...), len(finished)
}

// --- Tasks: My week -------------------------------------------------------------

type weekPage struct {
	Version    string
	Flash      flash
	JiraError  string
	JiraURL    func(string) string
	Week       time.Time
	Prev, Next string
	ThisWeek   bool
	CanEdit    bool
	Tasks      []weekTask
	ToGo, Done int
	Left       []weekTask // not finished last week
	InProgress []weekTask
	UpNext     []weekTask
	MoreOpen   int // the user's other In Progress and Up Next tasks
	Epics      []today.Epic
	Open       int
	Quiet      int
	Planned    int
	Tab        string
}

func (a *app) handleWeek(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	week := parseWeek(r.URL.Query().Get("week"), now)
	page := weekPage{Version: version, JiraURL: a.newJira(jc).URL, Tab: "week", Week: week,
		Prev: week.AddDate(0, 0, -7).Format("2006-01-02"), ThisWeek: week.Equal(review.WeekStart(now))}
	if next := week.AddDate(0, 0, 7); !next.After(review.WeekStart(now).AddDate(0, 0, 7)) {
		page.Next = next.Format("2006-01-02")
	}
	a.mu.Lock()
	page.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()
	if err := a.fillWeek(jc, &page); err != nil {
		page.JiraError = err.Error()
	}
	a.render(w, "week.html", page)
}

func (a *app) fillWeek(jc config.Jira, page *weekPage) error {
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		return err
	}
	page.Open = openCount(mine)
	if q, _, err := a.quietScreen(jc, mine, stale.DefaultDays); err == nil {
		page.Quiet = len(q.Items)
	}
	keys, err := a.myPlan(jc, page.Week)
	if err != nil {
		return err
	}
	before, err := a.myPlan(jc, page.Week.AddDate(0, 0, -7))
	if err != nil {
		return err
	}
	page.Planned = len(a.plannedNow(jc))
	issues, err := a.issuesFor(jc, slices.Concat(keys, before), mine)
	if err != nil {
		return err
	}
	a.syncEntries(jc, page.Week.AddDate(0, 0, -7), page.Week.AddDate(0, 0, 7))
	tracked, err := a.trackedIn(page.Week)
	if err != nil {
		return err
	}
	runningKey := ""
	if run := a.runningTimer(); run != nil {
		runningKey = run.Key
	}
	page.Tasks, page.Done = weekTasks(keys, issues)
	page.ToGo = len(page.Tasks) - page.Done
	for i := range page.Tasks {
		t := &page.Tasks[i]
		t.Tracked, t.Running = tracked[t.Key], t.Key == runningKey
	}
	if page.CanEdit = a.canPlan(page.Week); !page.CanEdit {
		return nil
	}

	lastWeek, err := a.trackedIn(page.Week.AddDate(0, 0, -7))
	if err != nil {
		return err
	}
	for _, k := range before {
		is, ok := issues[k]
		if !ok || is.StatusCategory == "done" || slices.Contains(keys, k) {
			continue
		}
		t := weekTask{Issue: is, Context: today.Context(is), Note: "no time last week"}
		if d := lastWeek[k]; d > 0 {
			t.Note = formatDuration(d) + " last week"
		}
		page.Left = append(page.Left, t)
	}
	// The user's own tasks, the ones tracked lately first.
	for _, t := range today.RankWork(mine, keysOf(mine), a.recentlyTracked()) {
		if t.Standing() || slices.Contains(keys, t.Key) || slices.Contains(before, t.Key) {
			continue
		}
		var to *[]weekTask
		switch strings.ToLower(t.Status) {
		case "in progress":
			to = &page.InProgress
		case "up next":
			to = &page.UpNext
		default:
			continue
		}
		if len(*to) == suggestMax {
			page.MoreOpen++
			continue
		}
		*to = append(*to, weekTask{Issue: t.Issue, Context: today.Context(t.Issue)})
	}
	for _, g := range today.Build(mine, nil, a.now()).Groups {
		page.Epics = append(page.Epics, g.Epics...)
	}
	return nil
}

// openCount is how many open tasks All my tasks lists.
func openCount(mine []jira.Issue) int {
	n := 0
	for _, is := range mine {
		if !is.IsEpic && !is.Standing() && is.ProjectKey != jira.ProtectedProject {
			n++
		}
	}
	return n
}

// trackedIn is the time the user tracked on each task in a week, from
// Clockwork's own log.
func (a *app) trackedIn(week time.Time) (map[string]time.Duration, error) {
	entries, err := a.store.Entries(week, week.AddDate(0, 0, 7))
	if err != nil {
		return nil, fmt.Errorf("couldn't read Clockwork's time log: %w", err)
	}
	out := map[string]time.Duration{}
	for _, e := range entries {
		out[e.Key] += e.Duration(a.now())
	}
	return out, nil
}

// handleWeekChange adds tasks to the user's week, takes one out, or puts
// them in a new order. The page sends a new order in the background, so
// that answers with a status alone.
func (a *app) handleWeekChange(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	week := parseWeek(r.PostForm.Get("week"), a.now())
	do, keys := r.PostForm.Get("do"), r.PostForm["key"]
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		err = errors.New("set up Jira first")
	} else {
		switch do {
		case "add":
			err = a.addToWeek(jc, week, keys)
		case "remove":
			err = a.changePlan(jc, week, func(old []string) []string {
				return slices.DeleteFunc(old, func(k string) bool { return slices.Contains(keys, k) })
			})
		case "order":
			err = a.changePlan(jc, week, func(old []string) []string { return reorder(old, keys) })
		default:
			err = errors.New("nothing to change")
		}
	}
	if do == "order" {
		if err != nil {
			log.Printf("reordering the week: %v", err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		a.setFlash("error", "Couldn't change your week: "+err.Error())
	}
	http.Redirect(w, r, "/tasks/week?week="+week.Format("2006-01-02"), http.StatusSeeOther)
}

// reorder puts the tasks of old in the given order. Any that aren't named
// keep their order at the end, and any that aren't in old are ignored.
func reorder(old, order []string) []string {
	var out []string
	for _, k := range order {
		if slices.Contains(old, k) {
			out = append(out, k)
		}
	}
	for _, k := range old {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func (a *app) addToWeek(jc config.Jira, week time.Time, keys []string) error {
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		return err
	}
	found, err := a.issuesFor(jc, keys, mine)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if is, ok := found[k]; !ok || is.IsEpic || is.ProjectKey == jira.ProtectedProject {
			return fmt.Errorf("%s isn't a task in Jira you can plan", k)
		}
	}
	return a.changePlan(jc, week, func(old []string) []string { return append(old, keys...) })
}

// handleWeekFind answers with the open tasks, anyone's, that match what's
// typed in the search box of My week.
func (a *app) handleWeekFind(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		writeWork(w, workReply{Error: "Set up Jira in Settings first."})
		return
	}
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	team, err := a.cachedTeamOpen(jc)
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	keys, err := a.myPlan(jc, parseWeek(r.URL.Query().Get("week"), a.now()))
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	words := strings.Fields(strings.ToLower(r.URL.Query().Get("q")))
	var found []jira.Issue
	for _, is := range slices.Concat(mine, team) {
		text := strings.ToLower(is.Key + " " + is.Summary + " " + is.ParentSummary)
		if len(words) > 0 && !slices.Contains(keys, is.Key) &&
			!slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			found = append(found, is)
		}
	}
	tasks := workTasks(today.RankWork(found, keysOf(mine), a.recentlyTracked()))
	writeWork(w, workReply{Tasks: tasks[:min(len(tasks), findMax)]})
}

// --- Team: Week plan ------------------------------------------------------------

type teamPlanPage struct {
	Version    string
	Flash      flash
	JiraError  string
	JiraURL    func(string) string
	Week       time.Time
	Prev, Next string
	ThisWeek   bool
	People     []personPlan
	Planned    int // people with a plan
}

type personPlan struct {
	Name     string
	Me       bool
	Tasks    []weekTask
	Done     int
	LastAll  int // tasks in the week before's plan
	LastDone int
}

func (a *app) handleTeamPlan(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	week := parseWeek(r.URL.Query().Get("week"), now)
	page := teamPlanPage{Version: version, JiraURL: a.newJira(jc).URL, Week: week,
		Prev: week.AddDate(0, 0, -7).Format("2006-01-02"), ThisWeek: week.Equal(review.WeekStart(now))}
	if next := week.AddDate(0, 0, 7); !next.After(review.WeekStart(now).AddDate(0, 0, 7)) {
		page.Next = next.Format("2006-01-02")
	}
	a.mu.Lock()
	page.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()
	page.People, err = a.teamPlans(jc, week, r.URL.Query().Get("fresh") != "")
	if err != nil {
		page.JiraError = err.Error()
	}
	for _, p := range page.People {
		if len(p.Tasks) > 0 {
			page.Planned++
		}
	}
	a.render(w, "teamplan.html", page)
}

// teamPlans lists the user, then everyone with a plan for the week or the
// one before it.
func (a *app) teamPlans(jc config.Jira, week time.Time, fresh bool) ([]personPlan, error) {
	me, err := a.whoAmI(jc)
	if err != nil {
		return nil, err
	}
	plans, err := a.weekPlans(jc, week, fresh)
	if err != nil {
		return nil, err
	}
	before, err := a.weekPlans(jc, week.AddDate(0, 0, -7), fresh)
	if err != nil {
		return nil, err
	}
	people := []jira.WeekPlan{me}
	var keys []string
	for _, p := range slices.Concat(plans, before) {
		keys = append(keys, p.Tasks...)
		if len(p.Tasks) > 0 && !slices.ContainsFunc(people, func(o jira.WeekPlan) bool { return o.AccountID == p.AccountID }) {
			people = append(people, p)
		}
	}
	slices.SortStableFunc(people[1:], func(x, y jira.WeekPlan) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	issues, err := a.issuesFor(jc, keys, nil)
	if err != nil {
		return nil, err
	}
	var out []personPlan
	for i, p := range people {
		pp := personPlan{Name: p.Name, Me: i == 0}
		pp.Tasks, pp.Done = weekTasks(planOf(plans, p.AccountID), issues)
		last, done := weekTasks(planOf(before, p.AccountID), issues)
		pp.LastAll, pp.LastDone = len(last), done
		out = append(out, pp)
	}
	return out, nil
}
