package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/stale"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// Week plans: the tasks each person means to work on in a week, most
// important first, and any EPs they plan as a whole. An EP in a plan
// suggests the person's own open tasks in it on Today. Plans are kept in Jira (see jira.PlanIssue), so everyone's
// Clockwork can show the whole team's.

const (
	planCacheFor = 30 * time.Second
	planMax      = 50 // tasks in one person's week
	planEPMax    = 20 // whole EPs in one person's week
	suggestMax   = 5  // tasks suggested under each heading
	suggestEPs   = 3  // EPs suggested for the week
	findMax      = 12 // search results
	findEPMax    = 4  // EPs among them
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

func planOf(plans []jira.WeekPlan, accountID string) jira.WeekPlan {
	for _, p := range plans {
		if p.AccountID == accountID {
			return p
		}
	}
	return jira.WeekPlan{}
}

// myPlan returns the user's own plan for a week.
func (a *app) myPlan(jc config.Jira, week time.Time) (jira.WeekPlan, error) {
	me, err := a.whoAmI(jc)
	if err != nil {
		return me, err
	}
	plans, err := a.weekPlans(jc, week, false)
	if err != nil {
		return me, err
	}
	return planOf(plans, me.AccountID), nil
}

// plannedNow is this week's plan, for pages that can do without it.
func (a *app) plannedNow(jc config.Jira) jira.WeekPlan {
	plan, err := a.myPlan(jc, review.WeekStart(a.now()))
	if err != nil {
		log.Print(err)
	}
	return plan
}

// weekForToday is this week's plan for the Today tab. Without the plan, the
// tab goes without it.
func (a *app) weekForToday(jc config.Jira, mine []jira.Issue) today.Week {
	var w today.Week
	plan := a.plannedNow(jc)
	issues, err := a.issuesFor(jc, plan.Tasks, mine)
	if err != nil {
		log.Printf("reading planned tasks: %v", err)
	}
	for _, k := range plan.Tasks {
		if is, ok := issues[k]; !ok {
			continue
		} else if is.StatusCategory == "done" {
			w.Done++
		} else {
			w.Tasks = append(w.Tasks, is)
		}
	}
	names := a.epNames(jc, plan.EPs, mine)
	tracked := a.recentlyTracked()
	for _, n := range plan.EPs {
		w.EPs = append(w.EPs, today.WeekEP{N: n, Title: names[n], Tasks: today.TasksOfEP(n, mine, tracked, plan.Tasks)})
	}
	return w
}

// openEPs returns the titles of the EPs that can be planned: those that
// aren't done, and those of the user's open tasks.
func (a *app) openEPs(jc config.Jira, mine []jira.Issue) map[int]string {
	titles := map[int]string{}
	for _, is := range mine {
		title := is.ParentSummary
		if is.IsEpic {
			title = is.Summary
		}
		if n := today.EPNumber(title); n != 0 && titles[n] == "" {
			titles[n] = title
		}
	}
	// The EP's own title in Jira beats a delivery epic's.
	for _, ep := range a.cachedEPs(jc) {
		if n := today.EPNumber(ep.Key); n != 0 {
			titles[n] = epLabel(n, ep.Summary)
		}
	}
	return titles
}

// epNames returns the titles of the given EPs, finished ones included.
func (a *app) epNames(jc config.Jira, eps []int, mine []jira.Issue) map[int]string {
	if len(eps) == 0 {
		return nil
	}
	titles := a.openEPs(jc, mine)
	var missing []string
	for _, n := range eps {
		if titles[n] == "" {
			titles[n] = epKey(n)
			missing = append(missing, epKey(n))
		}
	}
	found, err := a.issuesFor(jc, missing, nil)
	if err != nil {
		log.Printf("reading planned EPs: %v", err)
	}
	for k, is := range found {
		n := today.EPNumber(k)
		titles[n] = epLabel(n, is.Summary)
	}
	return titles
}

func epKey(n int) string { return jira.ProtectedProject + "-" + strconv.Itoa(n) }

// epLabel puts an EP's number in front of its title, unless it's there.
func epLabel(n int, title string) string {
	if today.EPNumber(title) == n {
		return title
	}
	return epKey(n) + " " + title
}

// splitEPs separates the EPs ("EP-82") from the tasks in a list of keys.
func splitEPs(keys []string) (tasks []string, eps []int) {
	for _, k := range keys {
		if rest, ok := strings.CutPrefix(k, jira.ProtectedProject+"-"); ok {
			if n, err := strconv.Atoi(rest); err == nil && n > 0 {
				eps = append(eps, n)
				continue
			}
		}
		tasks = append(tasks, k)
	}
	return tasks, eps
}

// unique drops repeats, keeping the order.
func unique[T comparable](in []T) []T {
	var out []T
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// canPlan reports whether a week's plan can still be changed: this week's
// and next week's can.
func (a *app) canPlan(week time.Time) bool {
	this := review.WeekStart(a.now())
	return week.Equal(this) || week.Equal(this.AddDate(0, 0, 7))
}

// changePlan replaces the user's plan for a week with what change makes of
// it. It starts from what's in Jira now, not from the cache.
func (a *app) changePlan(jc config.Jira, week time.Time, change func(*jira.WeekPlan)) error {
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
	old := planOf(plans, me.AccountID)
	me.Tasks, me.EPs = slices.Clone(old.Tasks), slices.Clone(old.EPs)
	change(&me)
	me.Tasks, me.EPs = unique(me.Tasks), unique(me.EPs)
	if len(me.Tasks) > planMax {
		return fmt.Errorf("a week can hold %d tasks", planMax)
	}
	if len(me.EPs) > planEPMax {
		return fmt.Errorf("a week can hold %d EPs", planEPMax)
	}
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

// weekEP is a whole EP in a plan, or suggested for one.
type weekEP struct {
	N     int
	Key   string
	Title string
	Mine  int // the user's open tasks in it
	Note  string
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
	EPs        []weekEP
	AddEPs     []weekEP   // suggested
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
	plan, err := a.myPlan(jc, page.Week)
	if err != nil {
		return err
	}
	last, err := a.myPlan(jc, page.Week.AddDate(0, 0, -7))
	if err != nil {
		return err
	}
	keys, before := plan.Tasks, last.Tasks
	page.Planned = len(a.plannedNow(jc).Tasks)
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
	names := a.epNames(jc, plan.EPs, mine)
	for _, n := range plan.EPs {
		page.EPs = append(page.EPs, weekEP{N: n, Key: epKey(n), Title: names[n], Mine: len(today.TasksOfEP(n, mine, nil, nil))})
	}
	if page.CanEdit = a.canPlan(page.Week); !page.CanEdit {
		return nil
	}
	page.AddEPs = a.suggestEPs(jc, mine, plan.EPs, last.EPs)

	lastWeek, err := a.trackedIn(page.Week.AddDate(0, 0, -7))
	if err != nil {
		return err
	}
	for _, k := range before {
		is, ok := issues[k]
		if !ok || is.IsSubtask || is.StatusCategory == "done" || slices.Contains(keys, k) {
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

// suggestEPs picks EPs to offer for a week: those planned the week before,
// then those the user has open tasks in, the ones tracked lately first.
func (a *app) suggestEPs(jc config.Jira, mine []jira.Issue, planned, before []int) []weekEP {
	open := a.openEPs(jc, mine)
	tracked := a.recentlyTracked()
	last := map[int]time.Time{}
	count := map[int]int{}
	for _, is := range mine {
		n := today.EPNumber(is.ParentSummary)
		if n == 0 || is.IsEpic || is.Standing() {
			continue
		}
		count[n]++
		if t := tracked[is.Key]; t.After(last[n]) {
			last[n] = t
		}
	}
	roadmap := a.cachedRoadmap(jc, false)
	var eps []today.WorkEP
	for n := range count {
		eps = append(eps, today.WorkEP{N: n, Roadmap: roadmap[n]})
	}
	today.RankEPs(eps, last, nil)
	order := slices.Clone(before)
	for _, e := range eps {
		order = append(order, e.N)
	}
	var out []weekEP
	for _, n := range unique(order) {
		if open[n] == "" || slices.Contains(planned, n) || len(out) == suggestEPs {
			continue
		}
		e := weekEP{N: n, Key: epKey(n), Title: open[n], Mine: count[n]}
		if slices.Contains(before, n) {
			e.Note = "planned last week"
		}
		out = append(out, e)
	}
	return out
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

// handleWeekChange adds tasks and EPs to the user's week, takes one out, or puts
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
			tasks, eps := splitEPs(keys)
			err = a.changePlan(jc, week, func(p *jira.WeekPlan) {
				p.Tasks = slices.DeleteFunc(p.Tasks, func(k string) bool { return slices.Contains(tasks, k) })
				p.EPs = slices.DeleteFunc(p.EPs, func(n int) bool { return slices.Contains(eps, n) })
			})
		case "order":
			err = a.changePlan(jc, week, func(p *jira.WeekPlan) { p.Tasks = reorder(p.Tasks, keys) })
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
	tasks, eps := splitEPs(keys)
	if len(eps) > 0 {
		open := a.openEPs(jc, mine)
		for _, n := range eps {
			if open[n] == "" {
				return fmt.Errorf("%s isn't an open EP in Jira", epKey(n))
			}
		}
	}
	found, err := a.issuesFor(jc, tasks, mine)
	if err != nil {
		return err
	}
	for _, k := range tasks {
		if is, ok := found[k]; !ok || is.IsEpic || is.IsSubtask || is.ProjectKey == jira.ProtectedProject {
			return fmt.Errorf("%s isn't a task in Jira you can plan", k)
		}
	}
	return a.changePlan(jc, week, func(p *jira.WeekPlan) {
		p.Tasks, p.EPs = append(p.Tasks, tasks...), append(p.EPs, eps...)
	})
}

// handleWeekFind answers with the EPs and open tasks, anyone's, that match
// what's typed in the search box of My week.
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
	plan, err := a.myPlan(jc, parseWeek(r.URL.Query().Get("week"), a.now()))
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	words := strings.Fields(strings.ToLower(r.URL.Query().Get("q")))
	matches := func(text string) bool {
		text = strings.ToLower(text)
		return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
	}
	var eps []today.WorkEP
	roadmap := a.cachedRoadmap(jc, false)
	hasMine := map[int]bool{}
	for _, is := range mine {
		hasMine[today.EPNumber(is.ParentSummary)] = true
	}
	for n, title := range a.openEPs(jc, mine) {
		if !slices.Contains(plan.EPs, n) && matches(epKey(n)+" "+title) {
			eps = append(eps, today.WorkEP{N: n, Title: title, Roadmap: roadmap[n]})
		}
	}
	today.RankEPs(eps, nil, hasMine)
	var reply workReply
	for _, e := range eps[:min(len(eps), findEPMax)] {
		reply.EPs = append(reply.EPs, workEP(e))
	}
	var found []jira.Issue
	for _, is := range slices.Concat(mine, team) {
		if !slices.Contains(plan.Tasks, is.Key) && matches(is.Key+" "+is.Summary+" "+is.ParentSummary) {
			found = append(found, is)
		}
	}
	tasks := workTasks(today.RankWork(found, keysOf(mine), a.recentlyTracked()))
	reply.Tasks = tasks[:min(len(tasks), findMax)]
	writeWork(w, reply)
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
	EPs      []weekEP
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
		if len(p.Tasks)+len(p.EPs) > 0 {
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
	var eps []int
	for _, p := range plans {
		eps = append(eps, p.EPs...)
	}
	for _, p := range slices.Concat(plans, before) {
		keys = append(keys, p.Tasks...)
		if len(p.Tasks)+len(p.EPs) > 0 && !slices.ContainsFunc(people, func(o jira.WeekPlan) bool { return o.AccountID == p.AccountID }) {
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
	names := a.epNames(jc, unique(eps), nil)
	var out []personPlan
	for i, p := range people {
		pp := personPlan{Name: p.Name, Me: i == 0}
		plan := planOf(plans, p.AccountID)
		pp.Tasks, pp.Done = weekTasks(plan.Tasks, issues)
		for _, n := range plan.EPs {
			pp.EPs = append(pp.EPs, weekEP{N: n, Key: epKey(n), Title: names[n]})
		}
		last, done := weekTasks(planOf(before, p.AccountID).Tasks, issues)
		pp.LastAll, pp.LastDone = len(last), done
		out = append(out, pp)
	}
	return out, nil
}
