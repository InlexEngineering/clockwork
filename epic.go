package main

import (
	"log"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// epicTitle names what a task is under: its EP ("EP-82 Pump upgrade"), or
// its epic when that isn't an EP, or "".
func epicTitle(is jira.Issue) string {
	if is.Standing() {
		return today.Context(is)
	}
	if !is.ParentIsEpic {
		return ""
	}
	return is.ParentSummary
}

// keepEpics remembers what tasks are under for the timer bar and the tray
// icon, which don't wait for Jira. The caller holds a.mu.
func (a *app) keepEpics(issues []jira.Issue) {
	if a.epics == nil {
		a.epics = map[string]string{}
	}
	for _, is := range issues {
		a.epics[is.Key] = epicTitle(is)
	}
}

// findRunningEpic reads what the running task is under from Jira if that
// isn't known yet, such as after Clockwork restarts, and then has the tray
// icon refreshed. If Jira can't be read, the tray's next refresh tries again.
func (a *app) findRunningEpic() {
	run, err := a.store.Running()
	if err != nil || run == nil {
		return
	}
	a.mu.Lock()
	_, known := a.epics[run.Key]
	a.mu.Unlock()
	if known {
		return
	}
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		return
	}
	found, err := a.newJira(jc).IssuesByKey([]string{run.Key})
	if err != nil {
		log.Printf("reading the epic of %s: %v", run.Key, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keepEpics([]jira.Issue{{Key: run.Key}}) // not asked for again if it wasn't found
	a.keepEpics(found)
	a.pokeTray()
}
