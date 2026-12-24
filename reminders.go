package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

// Reminders are the notifications Clockwork shows by itself: no timer
// running, a timer running for a long time, time missing at the end of the
// day, and a new version. This file decides when; notify.go shows them.

const (
	// remindersKey is where the time log's settings keep reminderSettings.
	remindersKey = "reminders"
	// dayEndsSoon is how long before the end of the working hours to say
	// what's missing from the day, while there is time to fix it.
	dayEndsSoon = 15 * time.Minute
	// dayEndedAgo is how long after the end it's still worth saying.
	dayEndedAgo = time.Hour
)

// reminderSettings is what is chosen in Settings.
type reminderSettings struct {
	NoTimer      bool    `json:"noTimer"`
	NoTimerMins  int     `json:"noTimerMins"`
	LongTimer    bool    `json:"longTimer"`
	LongHours    float64 `json:"longHours"`
	DayEnd       bool    `json:"dayEnd"`
	MissingHours float64 `json:"missingHours"` // unlogged time that is fine, such as lunch
	Update       bool    `json:"update"`
}

var defaultReminders = reminderSettings{
	NoTimer: true, NoTimerMins: 30,
	LongTimer: true, LongHours: 4,
	DayEnd: true, MissingHours: 1,
	Update: true,
}

func (a *app) reminderSettings() reminderSettings {
	s := defaultReminders
	v, err := a.store.Meta(remindersKey)
	if err == nil && v != "" {
		err = json.Unmarshal([]byte(v), &s)
	}
	if err != nil {
		log.Printf("reading the reminder settings: %v", err)
		return defaultReminders
	}
	return s
}

// handleRemindersSave saves the reminders card in Settings.
func (a *app) handleRemindersSave(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/setup", http.StatusSeeOther)
	problem := ""
	number := func(name, what string, min, max float64) float64 {
		n, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue(name)), 64)
		if (err != nil || !(n >= min && n <= max)) && problem == "" {
			problem = fmt.Sprintf("Nothing was saved: %s must be a number from %g to %g.", what, min, max)
		}
		return n
	}
	s := reminderSettings{
		NoTimer:      r.FormValue("no_timer") != "",
		NoTimerMins:  int(number("no_timer_mins", "the minutes with no timer", 5, 480)),
		LongTimer:    r.FormValue("long_timer") != "",
		LongHours:    number("long_hours", "the hours a timer runs", 0.5, 24),
		DayEnd:       r.FormValue("day_end") != "",
		MissingHours: number("missing_hours", "the hours not logged", 0, 12),
		Update:       r.FormValue("update") != "",
	}
	if problem != "" {
		a.setFlash("error", problem)
		return
	}
	b, err := json.Marshal(s)
	if err == nil {
		err = a.store.SetMeta(remindersKey, string(b))
	}
	if err != nil {
		a.setFlash("error", "Couldn't save the reminders: "+err.Error())
		return
	}
	a.setFlash("ok", "Reminders saved.")
}

// checkReminders shows the reminders that are due. Each is shown once: per
// stretch without a timer, per long timer, per day and per new version.
func (a *app) checkReminders(now time.Time) {
	if !a.remindMu.TryLock() {
		return // still showing the last ones
	}
	defer a.remindMu.Unlock()
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		return
	}
	a.mu.Lock()
	idle := a.activity.idle
	a.mu.Unlock()
	if idle {
		return // nobody is there to see them
	}
	s := a.reminderSettings()

	if rel := a.availableUpdate(); s.Update && rel != nil {
		a.remindOnce("update", rel.Tag, func() notice {
			return notice{Title: "Clockwork " + rel.Tag + " is available", Body: "Open Settings to update."}
		})
	}

	away, err := a.store.AwayPending()
	if err != nil {
		log.Printf("reminders: %v", err)
		return
	}
	run, err := a.store.Running()
	if err != nil {
		log.Printf("reminders: %v", err)
		return
	}
	// With a question about time away open, that is what needs an answer.
	if s.LongTimer && run != nil && len(away) == 0 && run.Duration(now) >= hoursOf(s.LongHours) {
		a.remindOnce("long", fmt.Sprintf("%d/%g", run.ID, s.LongHours), func() notice {
			return notice{Title: "Timer running for " + formatDuration(run.Duration(now)),
				Body: clip(run.Description(), 120) + " has been running since " + a.clockText(run.Start) + ". Are you still on it?"}
		})
	}

	from, to := a.workingHours().On(now)
	if to == 0 {
		return // a day off, or no working hours set
	}
	start, end := atSecond(now, from), atSecond(now, to)
	soon := end.Add(-dayEndsSoon)
	switch {
	case s.DayEnd && !now.Before(soon) && now.Before(end.Add(dayEndedAgo)):
		if a.dayEndText(start, end, now, s) != "" {
			// It may have been logged on another computer.
			a.syncEntries(jc, startOfDay(now), startOfDay(now).AddDate(0, 0, 1))
		}
		if text := a.dayEndText(start, end, now, s); text != "" {
			a.remindOnce("day", now.Format("2006-01-02"), func() notice {
				return notice{Title: "Before you finish today", Body: text}
			})
		}
	case s.NoTimer && run == nil && len(away) == 0 && !now.Before(start) && now.Before(end):
		wait := time.Duration(s.NoTimerMins) * time.Minute
		if now.Sub(a.untimedSince(start, now)) >= wait {
			a.syncEntries(jc, startOfDay(now), startOfDay(now).AddDate(0, 0, 1))
		}
		since := a.untimedSince(start, now)
		if now.Sub(since) >= wait {
			a.remindOnce("none", strconv.FormatInt(since.Unix(), 10), func() notice {
				return notice{Title: "No timer is running", Body: "Nothing has been timed since " + a.clockText(since) + ". What are you working on?"}
			})
		}
	}
}

func hoursOf(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }

// remindOnce shows a reminder, unless the last one of its kind was for the
// same thing. That is saved, so opening Clockwork again doesn't repeat it.
func (a *app) remindOnce(kind, about string, make func() notice) {
	key := "reminded:" + kind
	if last, err := a.store.Meta(key); err != nil || last == about {
		return
	}
	if err := a.store.SetMeta(key, about); err != nil {
		log.Printf("reminders: %v", err)
		return // it would be shown again and again
	}
	n := make()
	n.Kind = kind
	a.notify(n)
}

// around returns the entries that can overlap the day of now, in order.
func (a *app) around(now time.Time) []timelog.Entry {
	es, err := a.store.Entries(startOfDay(now).AddDate(0, 0, -1), startOfDay(now).AddDate(0, 0, 1))
	if err != nil {
		log.Printf("reminders: %v", err)
	}
	return es
}

// untimedSince is when the time without a timer began: the start of the
// working day, the end of the last entry, or when the user or Clockwork was
// last back, whichever is latest. It's now if an entry covers now, such as a
// day of leave.
func (a *app) untimedSince(start, now time.Time) time.Time {
	since := start
	later := func(t time.Time) {
		if t.After(since) {
			since = t
		}
	}
	a.mu.Lock()
	later(a.activity.back)
	a.mu.Unlock()
	later(a.started)
	for _, e := range a.around(now) {
		if !e.Start.After(now) {
			later(e.Start.Add(e.Duration(now)))
		}
	}
	if since.After(now) {
		return now
	}
	return since
}

// dayEndText says what's missing from the day's time, or "" if nothing is.
func (a *app) dayEndText(start, end, now time.Time, s reminderSettings) string {
	var parts []string
	if now.Before(end) {
		end = now
	}
	if gap := unlogged(a.around(now), start, end, now).Truncate(time.Minute); gap > hoursOf(s.MissingHours) {
		parts = append(parts, formatDuration(gap)+" of your working hours isn't logged.")
	}
	un, err := a.store.Unsent()
	if err != nil {
		log.Printf("reminders: %v", err)
	}
	n := 0
	for _, e := range un {
		if now.Sub(e.End) >= retryEvery { // not one being sent right now
			n++
		}
	}
	if n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s in Jira yet.", n, plural(n, "entry isn't", "entries aren't")))
	}
	return strings.Join(parts, " ")
}

// unlogged is how much of [from, to) no entry covers. The entries are in
// order of their start.
func unlogged(entries []timelog.Entry, from, to, now time.Time) time.Duration {
	var gap time.Duration
	at := from
	for _, e := range entries {
		start, end := e.Start, e.Start.Add(e.Duration(now))
		if !start.Before(to) {
			break
		}
		if start.After(at) {
			gap += start.Sub(at)
		}
		if end.After(at) {
			at = end
		}
	}
	if to.After(at) {
		gap += to.Sub(at)
	}
	return gap
}
