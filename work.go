package main

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// The "What are you working on?" box, at the top of every page while no
// timer is running. The page fetches ranked suggestions from here and does
// the matching as you type.

const (
	workRecentDays = 14              // how far back "Recent" looks
	epsCacheFor    = 5 * time.Minute // EP titles rarely change
)

type workTask struct {
	Key      string `json:"key"`
	Summary  string `json:"summary"`
	Epic     string `json:"epic"`
	Status   string `json:"status"`
	Section  string `json:"section"`
	Who      string `json:"who,omitempty"` // a teammate it's assigned to
	Standing bool   `json:"standing,omitempty"`
}

type workEP struct {
	N       int    `json:"n"`
	Title   string `json:"title"`
	Roadmap string `json:"roadmap"`
	Section string `json:"section,omitempty"`
}

type workEpic struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
}

type workReply struct {
	Error string     `json:"error,omitempty"`
	EPs   []workEP   `json:"eps,omitempty"`
	Tasks []workTask `json:"tasks,omitempty"`
	Epics []workEpic `json:"epics,omitempty"` // where an EP's new tasks can go
}

func writeWork(w http.ResponseWriter, v workReply) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("work suggestions: %v", err)
	}
}

// jiraReady reports whether Jira is set up, for showing the box.
func jiraReady() bool {
	jc, err := config.LoadJira()
	return err == nil && jc.Complete()
}

// handleWork answers with the user's own tasks and the EPs to choose from.
func (a *app) handleWork(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		writeWork(w, workReply{Error: "Set up Jira in Settings first."})
		return
	}
	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	tracked := a.recentlyTracked()
	// A planned task can be a teammate's, or one nobody has.
	plan := a.plannedNow(jc)
	planned := plan.Tasks
	known, err := a.issuesFor(jc, planned, issues)
	if err != nil {
		log.Printf("reading planned tasks: %v", err)
	}
	all := slices.Clone(issues)
	for _, is := range known {
		all = append(all, is) // RankWork drops the repeats
	}
	mine := keysOf(issues)
	tasks := workTasks(today.LiftPlanned(today.RankWork(all, mine, tracked), planned))
	for i := range tasks {
		if t := &tasks[i]; t.Section == today.WorkPlanned && !mine[t.Key] && !t.Standing {
			t.Who = known[t.Key].Assignee
		}
	}
	var plannedTasks []jira.Issue
	for _, k := range planned {
		if is, ok := known[k]; ok && is.StatusCategory != "done" {
			plannedTasks = append(plannedTasks, is)
		}
	}
	writeWork(w, workReply{
		Tasks: tasks,
		EPs:   a.workEPs(jc, issues, tracked, plan.EPs, plannedTasks),
	})
}

// handleWorkEP answers with every open task of one EP, whoever has it.
func (a *app) handleWorkEP(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n <= 0 {
		http.NotFound(w, r)
		return
	}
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
	epics, err := a.epicsOf(jc, n)
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	var out workReply
	var keys []string
	for _, e := range epics {
		keys = append(keys, e.Key)
		out.Epics = append(out.Epics, workEpic{Key: e.Key, Summary: e.Summary})
	}
	tasks, err := a.newJira(jc).OpenChildren(keys)
	if err != nil {
		writeWork(w, workReply{Error: err.Error()})
		return
	}
	// And the user's own, in an epic that search didn't find.
	for _, is := range mine {
		if !is.IsEpic && today.EPNumber(is.ParentSummary) == n {
			tasks = append(tasks, is)
		}
	}
	out.Tasks = workTasks(today.RankWork(tasks, keysOf(mine), a.recentlyTracked()))
	writeWork(w, out)
}

// epicsOf returns the open epics an EP's tasks live under, leaving out
// those that only mention it and belong to another EP.
func (a *app) epicsOf(jc config.Jira, n int) ([]jira.Issue, error) {
	found, err := a.newJira(jc).EpicsForEP(n)
	if err != nil {
		return nil, err
	}
	var out []jira.Issue
	for _, e := range found {
		if ep := today.EPNumber(e.Summary); (ep == 0 || ep == n) && e.ProjectKey != jira.ProtectedProject {
			out = append(out, e)
		}
	}
	return out, nil
}

func keysOf(issues []jira.Issue) map[string]bool {
	m := map[string]bool{}
	for _, is := range issues {
		m[is.Key] = true
	}
	return m
}

func (a *app) recentlyTracked() map[string]time.Time {
	now := a.now()
	m, err := a.store.LastTracked(now.AddDate(0, 0, -workRecentDays), now)
	if err != nil {
		log.Printf("reading recent tasks: %v", err)
	}
	return m
}

func workTasks(ranked []today.WorkTask) []workTask {
	out := make([]workTask, 0, len(ranked))
	for _, t := range ranked {
		wt := workTask{Key: t.Key, Summary: t.Summary, Epic: t.ParentSummary, Status: t.Status, Section: t.Section, Standing: t.Standing()}
		if t.Section == today.WorkTeam {
			wt.Who = t.Assignee
		}
		out = append(out, wt)
	}
	return out
}

// workEPs lists the EPs that aren't done, in sections: this week's first,
// both those planned as a whole and those of the tasks planned.
func (a *app) workEPs(jc config.Jira, issues []jira.Issue, tracked map[string]time.Time, planned []int, plannedTasks []jira.Issue) []workEP {
	titles := map[int]string{}
	mine := map[int]bool{}
	last := map[int]time.Time{}
	note := func(is jira.Issue) {
		title := is.ParentSummary
		if is.IsEpic {
			title = is.Summary
		}
		n := today.EPNumber(title)
		if n == 0 {
			return
		}
		if titles[n] == "" {
			titles[n] = title
		}
		if t := tracked[is.Key]; t.After(last[n]) {
			last[n] = t
		}
	}
	known := map[string]bool{}
	for _, is := range issues {
		known[is.Key] = true
		note(is)
		if n := today.EPNumber(is.ParentSummary); n != 0 {
			mine[n] = true
		}
	}
	planned = slices.Clone(planned)
	for _, is := range plannedTasks {
		note(is)
		if n := today.EPNumber(is.ParentSummary); n != 0 {
			planned = append(planned, n)
		}
	}
	// Tasks tracked lately that are finished, or a teammate's.
	var others []string
	for k := range tracked {
		if !known[k] {
			others = append(others, k)
		}
	}
	if more, err := a.newJira(jc).IssuesByKey(others); err == nil {
		for _, is := range more {
			note(is)
		}
	}
	// The EP's own title in Jira beats a delivery epic's.
	for _, ep := range a.cachedEPs(jc) {
		if n, err := strconv.Atoi(strings.TrimPrefix(ep.Key, jira.ProtectedProject+"-")); err == nil {
			titles[n] = ep.Summary
		}
	}
	roadmap := a.cachedRoadmap(jc, false)
	var eps []today.WorkEP
	for n, title := range titles {
		eps = append(eps, today.WorkEP{N: n, Title: title, Roadmap: roadmap[n]})
	}
	today.RankEPs(eps, last, mine)
	eps = today.SectionEPs(eps, planned, last, mine)
	out := make([]workEP, 0, len(eps))
	for _, e := range eps {
		out = append(out, workEP(e))
	}
	return out
}

// cachedEPs returns the EP ideas. Without them the box still offers the EPs
// of the user's own tasks.
func (a *app) cachedEPs(jc config.Jira) []jira.Issue {
	a.mu.Lock()
	old, at := a.eps, a.epsAt
	a.mu.Unlock()
	if old != nil && a.now().Sub(at) < epsCacheFor {
		return old
	}
	eps, err := a.newJira(jc).EPs()
	if err != nil {
		log.Printf("reading EPs: %v", err)
		return old
	}
	a.mu.Lock()
	a.eps, a.epsAt = eps, a.now()
	a.mu.Unlock()
	return eps
}

// startTime is when a new timer should start: now, or the end of the entry
// named by "after", as long as nothing has been tracked since.
func (a *app) startTime(r *http.Request) (at time.Time, problem string) {
	now := a.now()
	after := r.FormValue("after")
	if after == "" {
		return now, ""
	}
	id, _ := strconv.ParseInt(after, 10, 64)
	e, err := a.store.Get(id)
	if err != nil || e.Running() || e.Away() || e.End.After(now) || e.End.Before(startOfDay(now)) {
		return now, "Can't start from the end of that entry any more. Nothing was started."
	}
	// Look back a day too, for an entry that ran past midnight.
	entries, err := a.store.Entries(startOfDay(now).AddDate(0, 0, -1), now.Add(time.Second))
	if err != nil {
		return now, "Couldn't read Clockwork's time log: " + err.Error()
	}
	for _, o := range entries {
		if o.Running() || o.End.After(e.End) {
			return now, "There is already time tracked after that entry. Nothing was started."
		}
	}
	return e.End, ""
}

// handleWorkStart starts a timer on the task picked in the box, or the one
// an earlier entry was on. Unlike Start on Today it can be any task: one that
// nobody has is assigned to the user, and a teammate's or a finished one is
// only timed, never changed.
func (a *app) handleWorkStart(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, backTo(r), http.StatusSeeOther)
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	key := strings.ToUpper(strings.TrimSpace(r.FormValue("key")))
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		a.setFlash("error", err.Error())
		return
	}
	at, problem := a.startTime(r)
	if problem != "" {
		a.setFlash("error", problem)
		return
	}
	startMine := func() bool {
		for _, is := range mine {
			if is.Key == key && !is.IsEpic {
				a.start(jc, is, true, at)
				return true
			}
		}
		return false
	}
	if startMine() {
		return
	}
	if parent := a.taskOf(jc, key); parent.Key != "" {
		note := " " + key + " is a subtask, so the time goes on its task."
		defer a.addToFlash(note)
		if key = parent.Key; startMine() {
			return
		}
	}
	// Read it afresh: somebody may have picked it up in the meantime.
	jc2 := a.newJira(jc)
	found, err := jc2.IssuesByKey([]string{key})
	if err != nil {
		a.setFlash("error", err.Error())
		return
	}
	var task *jira.Issue
	for i := range found {
		is := found[i]
		if is.Key == key && !is.IsEpic && is.ProjectKey != jira.ProtectedProject {
			task = &is
		}
	}
	if task == nil {
		a.setFlash("error", "Couldn't start "+key+": it isn't a task in Jira you can track time on.")
		return
	}
	if task.Standing() {
		a.start(jc, *task, false, at)
		return
	}
	if task.StatusCategory == "done" {
		a.start(jc, *task, false, at)
		a.addToFlash(" It's " + task.Status + " in Jira, and its status wasn't changed.")
		return
	}
	if task.Assignee != "" {
		a.start(jc, *task, false, at)
		a.addToFlash(" It's assigned to " + task.Assignee + ", so nothing else about it was changed.")
		return
	}
	note := " Assigned it to you."
	if err := jc2.AssignToMe(key); err != nil {
		note = " Couldn't assign it to you: " + err.Error()
	} else {
		a.cachedIssues(jc, true)
	}
	a.start(jc, *task, true, at)
	a.addToFlash(note)
}

// taskOf returns the task a subtask belongs to, or no task if key isn't a
// subtask or can't be read. Time goes on the task: its subtasks are only its
// checklist. One can still turn up here if its time was logged in Jira itself.
func (a *app) taskOf(jc config.Jira, key string) jira.Issue {
	api := a.newJira(jc)
	find := func(key string) jira.Issue {
		found, err := api.IssuesByKey([]string{key})
		if err != nil {
			log.Printf("reading %s: %v", key, err)
		}
		for _, is := range found {
			if is.Key == key {
				return is
			}
		}
		return jira.Issue{}
	}
	if is := find(key); is.IsSubtask && is.ParentKey != "" {
		return find(is.ParentKey)
	}
	return jira.Issue{}
}

// addToFlash adds to the message the next page shows.
func (a *app) addToFlash(text string) {
	a.mu.Lock()
	a.flash.Text += text
	a.mu.Unlock()
}
