package main

import (
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// A task's subtasks are its checklist, in the task popup. A change to one is
// saved in Jira straight away.

// handleSubtaskAdd adds a subtask to a task.
func (a *app) handleSubtaskAdd(w http.ResponseWriter, r *http.Request) {
	a.changeSubtasks(w, r, "add it", func(api jiraAPI, key string) error {
		return api.AddSubtask(key, r.FormValue("summary"))
	})
}

// handleSubtaskDone ticks a subtask off, or back on.
func (a *app) handleSubtaskDone(w http.ResponseWriter, r *http.Request) {
	sub := strings.ToUpper(r.PathValue("sub"))
	a.changeSubtasks(w, r, "change "+sub, func(api jiraAPI, key string) error {
		return api.SetSubtaskDone(key, sub, r.FormValue("done") == "true")
	})
}

// changeSubtasks makes a change and answers with the checklist as it is in
// Jira afterwards, saying so if the change failed.
func (a *app) changeSubtasks(w http.ResponseWriter, r *http.Request, what string, change func(api jiraAPI, key string) error) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Error(w, "Jira isn't set up", http.StatusServiceUnavailable)
		return
	}
	api, key := a.newJira(jc), strings.ToUpper(r.PathValue("key"))
	problem := ""
	if err := change(api, key); err != nil {
		log.Printf("changing the subtasks of %s: %v", key, err)
		problem = "Couldn't " + what + ": " + err.Error()
	}
	task, err := api.Task(key)
	if err != nil {
		log.Printf("reading %s: %v", key, err)
		http.Error(w, "Couldn't read the task from Jira", http.StatusBadGateway)
		return
	}
	a.countSubtasks(task)
	w.Header().Set("Cache-Control", "no-store")
	// The popup only sends changes where the space has subtasks.
	a.render(w, "subtasks", taskView{Task: task, LinkTo: api.URL, CanAddSubtask: !task.Standing && !task.IsSubtask, SubtaskError: problem})
}

// countSubtasks corrects a task's count in the lists kept from Jira, whose
// search takes a moment to notice a change.
func (a *app) countSubtasks(task jira.Task) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keepSubtaskCounts([]jira.Issue{{Key: task.Key, Subtasks: len(task.Subtasks), SubtasksDone: task.SubtasksDone()}})
	for _, list := range []*[]jira.Issue{&a.issues, &a.teamOpen} {
		i := slices.IndexFunc(*list, func(is jira.Issue) bool { return is.Key == task.Key })
		if i < 0 {
			continue
		}
		*list = slices.Clone(*list) // a page may be reading the old one
		(*list)[i].Subtasks, (*list)[i].SubtasksDone = len(task.Subtasks), task.SubtasksDone()
	}
}

// subtaskCount is how many subtasks a task has, and how many are done.
type subtaskCount struct {
	total, done int
	at          time.Time // when it was read
}

// keepSubtaskCounts remembers the tasks' counts for the timer bar, which is on
// every page and doesn't wait for Jira, and for the tracked entries. The caller holds a.mu.
func (a *app) keepSubtaskCounts(issues []jira.Issue) {
	if a.subtaskCounts == nil {
		a.subtaskCounts = map[string]subtaskCount{}
	}
	for _, is := range issues {
		a.subtaskCounts[is.Key] = subtaskCount{is.Subtasks, is.SubtasksDone, a.now()}
	}
}

// countTracked reads the subtask counts of tracked tasks that aren't among the
// user's open ones, such as finished ones, as often as the task list is read.
func (a *app) countTracked(jc config.Jira, entries []timelog.Entry, mine []jira.Issue) {
	fresh := map[string]bool{}
	for _, is := range mine {
		fresh[is.Key] = true
	}
	var keys []string
	a.mu.Lock()
	for _, e := range entries {
		c, ok := a.subtaskCounts[e.Key]
		if fresh[e.Key] || ok && a.now().Sub(c.at) < jiraCacheFor {
			continue
		}
		fresh[e.Key] = true
		keys = append(keys, e.Key)
	}
	a.mu.Unlock()
	if len(keys) == 0 {
		return
	}
	found, err := a.newJira(jc).IssuesByKey(keys)
	if err != nil {
		log.Printf("reading the subtasks of tracked tasks: %v", err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keepSubtaskCounts(found)
	a.keepEpics(found)
	for _, k := range keys { // one that wasn't found isn't asked for again yet
		c := a.subtaskCounts[k]
		c.at = a.now()
		a.subtaskCounts[k] = c
	}
}

// addSubtaskCounts gives each tracked entry its task's count.
func (a *app) addSubtaskCounts(l today.List) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range l.Days {
		for i := range d.Entries {
			e := &d.Entries[i]
			c := a.subtaskCounts[e.Key]
			e.Subtasks, e.SubtasksDone = c.total, c.done
		}
	}
}
