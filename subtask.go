package main

import (
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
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
type subtaskCount struct{ total, done int }

// keepSubtaskCounts remembers the tasks' counts for the timer bar, which is on
// every page and doesn't wait for Jira. The caller holds a.mu.
func (a *app) keepSubtaskCounts(issues []jira.Issue) {
	if a.subtaskCounts == nil {
		a.subtaskCounts = map[string]subtaskCount{}
	}
	for _, is := range issues {
		a.subtaskCounts[is.Key] = subtaskCount{is.Subtasks, is.SubtasksDone}
	}
}
