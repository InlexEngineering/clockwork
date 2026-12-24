package main

import (
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
)

const (
	// trayRecent is how many recent tasks the tray menu offers.
	trayRecent = 5
	// trayRecentDays is how far back the tray looks for recent tasks.
	trayRecentDays = 14
	// trayTipMax is the longest tooltip Windows shows (128 UTF-16 units,
	// including the terminator).
	trayTipMax = 127
)

// trayView is what the system tray icon shows.
type trayView struct {
	Running bool       // a timer is running
	Tooltip string     // shown when hovering over the icon
	Task    trayTask   // the running task
	Epic    string     // the EP or epic it's under, "" if none or not known yet
	Recent  []trayTask // recent tasks to switch to, newest first
}

type trayTask struct {
	Key, Summary string
}

// Label is the task as the menu shows it.
func (t trayTask) Label() string {
	return menuText(t.Key + "  " + t.Summary)
}

// menuText fits text on a menu line. Windows takes a single & as marking
// the next letter as a shortcut, so each one is doubled.
func menuText(s string) string {
	return strings.ReplaceAll(clip(s, 60), "&", "&&")
}

// Now is what the top of the menu says about the timer: the running task and
// the EP or epic it's under, if any.
func (v trayView) Now() (task, epic string) {
	if !v.Running {
		return "No timer running", ""
	}
	return v.Task.Label(), menuText(v.Epic)
}

// trayView works out what the tray icon should show now.
func (a *app) trayView() trayView {
	now := a.now()
	var v trayView
	run, err := a.store.Running()
	switch {
	case err != nil:
		v.Tooltip = "Clockwork"
	case run == nil:
		v.Tooltip = "Clockwork: no timer running"
	default:
		v.Running = true
		v.Task = trayTask{Key: run.Key, Summary: run.Summary}
		a.mu.Lock()
		v.Epic = a.epics[run.Key]
		a.mu.Unlock()
		v.Tooltip = "Clockwork: " + run.Key + " " + run.Summary
		if d := formatDuration(run.Duration(now)); d != "" {
			v.Tooltip = clip(v.Tooltip, trayTipMax-len(", ")-len(d)) + ", " + d
		}
	}
	if away, err := a.store.AwayPending(); err == nil && len(away) > 0 {
		v.Tooltip = "Clockwork: say what to do with the time you were away"
	}
	v.Tooltip = clip(v.Tooltip, trayTipMax)

	entries, err := a.store.Entries(now.AddDate(0, 0, -trayRecentDays), now.Add(time.Second))
	if err != nil {
		return v
	}
	seen := map[string]bool{}
	if run != nil {
		seen[run.Key] = true
	}
	for i := len(entries) - 1; i >= 0 && len(v.Recent) < trayRecent; i-- {
		e := entries[i]
		if seen[e.Key] {
			continue
		}
		seen[e.Key] = true
		v.Recent = append(v.Recent, trayTask{Key: e.Key, Summary: e.Summary})
	}
	return v
}

// trayStop stops the running timer from the tray menu.
func (a *app) trayStop() {
	a.userHere()
	stopped, err := a.store.Stop(a.now())
	switch {
	case err != nil:
		a.setFlash("error", "Couldn't stop the timer: "+err.Error())
	case stopped != nil:
		jc, _ := config.LoadJira()
		a.setFlash("ok", a.stoppedText(jc, stopped))
	}
}

// trayStart starts a timer on a recent task from the tray menu. A task that
// is still open in Jira is started just as Start on Today would; one that
// isn't (closed since, or Jira can't be reached) still gets the timer, but
// its status is left alone.
func (a *app) trayStart(t trayTask) {
	a.userHere()
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	task, move := jira.Issue{Key: t.Key, Summary: t.Summary}, false
	if issues, err := a.cachedIssues(jc, false); err == nil {
		mine := func(key string) bool {
			for _, is := range issues {
				if is.Key == key && !is.IsEpic {
					task, move = is, true
				}
			}
			return move
		}
		if !mine(t.Key) {
			if parent := a.taskOf(jc, t.Key); parent.Key != "" && !mine(parent.Key) {
				task = parent
			}
		}
	}
	a.start(jc, task, move, a.now())
}

// clip shortens s to at most n bytes, ending with "…" if it was cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	const dots = "…"
	if n <= len(dots) {
		return s[:0]
	}
	cut := n - len(dots)
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], " ") + dots
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
