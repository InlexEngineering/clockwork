package main

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

const (
	// awayAfter is how long with the PC asleep, or Clockwork closed, counts
	// as being away from the PC.
	awayAfter = 10 * time.Minute
	// activityEvery is how often Clockwork checks in.
	activityEvery = 30 * time.Second
)

// activity is what Clockwork knows about when the user was last at the PC.
type activity struct {
	lastActive time.Time
	loaded     bool
}

// watchActivity checks for the user being away while a timer runs, for as
// long as Clockwork runs.
func (a *app) watchActivity() {
	for {
		a.checkActivity(a.now())
		time.Sleep(activityEvery)
	}
}

// checkActivity notes that the PC is awake and Clockwork is running. When
// it finds a gap of awayAfter or more since it last checked, with a timer
// running, the PC was asleep or Clockwork was closed: the timer is marked as
// having run while the user was away, and the Clockwork window is brought up
// to ask what to do with that time.
//
// The last check is saved, so a timer left running overnight is caught the
// next time Clockwork runs. Clockwork deliberately doesn't watch keyboard or
// mouse input: antivirus software treats that as suspicious.
func (a *app) checkActivity(now time.Time) {
	seen := now
	a.mu.Lock()
	if !a.activity.loaded {
		a.activity.lastActive, _ = a.store.MetaTime("last_active")
		a.activity.loaded = true
	}
	last := a.activity.lastActive
	if !seen.After(last) {
		a.mu.Unlock()
		return // no input since the last check
	}
	a.activity.lastActive = seen
	a.mu.Unlock()
	a.store.SetMetaTime("last_active", seen)

	if last.IsZero() || seen.Sub(last) < awayAfter {
		return
	}
	run, err := a.store.Running()
	if err != nil || run == nil {
		return
	}
	from := last
	if from.Before(run.Start) {
		from = run.Start
	}
	if seen.Sub(from) < awayAfter {
		return
	}
	if err := a.store.SetAway(run.ID, from, seen); err != nil {
		log.Printf("marking away time: %v", err)
		return
	}
	log.Printf("away from %s to %s with %s running", from.Format(time.Kitchen), seen.Format(time.Kitchen), run.Key)
	if a.openPage != nil {
		a.openPage("/")
	}
}

// awayView is one "you were away" question on the Today page.
type awayView struct {
	ID      int64
	Key     string
	Summary string
	Start   time.Time
	From    time.Time
	Until   time.Time
	Running bool
}

// Before is the time tracked before the user left.
func (v awayView) Before() time.Duration { return v.From.Sub(v.Start) }

// Gone is how long the user was away.
func (v awayView) Gone() time.Duration { return v.Until.Sub(v.From) }

func (a *app) awayViews() []awayView {
	es, err := a.store.AwayPending()
	if err != nil {
		return nil
	}
	out := make([]awayView, 0, len(es))
	for _, e := range es {
		out = append(out, awayView{ID: e.ID, Key: e.Key, Summary: e.Summary, Start: e.Start, From: e.AwayFrom, Until: e.AwayUntil, Running: e.Running()})
	}
	return out
}

// handleAway answers a "you were away" question: stop the timer when the
// user left, drop the away time and carry on, or keep all of it.
func (a *app) handleAway(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	e, err := a.store.Get(id)
	if err != nil || !e.Away() {
		a.setFlash("ok", "That was already answered.")
		return
	}
	jc, _ := config.LoadJira()
	at := e.AwayFrom.Local().Format("3:04 pm")
	switch r.FormValue("do") {
	case "stop":
		stopped, err := a.store.StopAt(id, e.AwayFrom)
		if err != nil {
			a.setFlash("error", "Couldn't stop the timer: "+err.Error())
			return
		}
		a.setFlash("ok", fmt.Sprintf("Stopped %s at %s. %s", e.Key, at, a.stoppedText(jc, stopped)))
	case "skip":
		stopped, started, err := a.store.SkipAway(id)
		if err != nil {
			a.setFlash("error", "Couldn't change the timer: "+err.Error())
			return
		}
		a.setFlash("ok", fmt.Sprintf("%s Restarted %s from %s.", a.stoppedText(jc, stopped), started.Key, started.Start.Local().Format("3:04 pm")))
	case "keep":
		if err := a.store.KeepAway(id); err != nil {
			a.setFlash("error", "Couldn't keep the time: "+err.Error())
			return
		}
		msg := "Kept the time on " + e.Key + "."
		if !e.Running() {
			msg = a.stoppedText(jc, &timelog.Entry{ID: e.ID, Key: e.Key})
		}
		a.setFlash("ok", msg)
	default:
		a.setFlash("error", "Pick what to do with the time.")
	}
}
