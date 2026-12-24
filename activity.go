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
	// awayAfter is how long without keyboard or mouse input, with the PC
	// asleep, or with Clockwork closed counts as being away from the PC. The
	// idle time in web/static/app.js must match it.
	awayAfter = 10 * time.Minute
	// activityEvery is how often Clockwork checks in.
	activityEvery = 30 * time.Second
)

// activity is what Clockwork knows about when the user was last at the PC.
type activity struct {
	lastActive time.Time
	loaded     bool
	idle       bool      // the Clockwork window says the user has left
	back       time.Time // when the user last came back from being away
}

// watchActivity checks for the user being away while a timer runs, for as
// long as Clockwork runs.
func (a *app) watchActivity() {
	for {
		a.checkActivity(a.now())
		go a.checkReminders(a.now())
		time.Sleep(activityEvery)
	}
}

// checkActivity notes that the PC is awake and Clockwork is running. A gap
// of awayAfter or more since the last check means the PC was asleep or
// Clockwork was closed. The last check is saved, so a timer left running
// overnight is caught the next time Clockwork runs.
//
// Someone who walks away from a PC that stays awake is noticed by the
// Clockwork window instead (see handleActivity). The exe deliberately
// doesn't watch keyboard or mouse input: antivirus software treats that as
// suspicious.
func (a *app) checkActivity(now time.Time) {
	if a.seen(now, false) && a.openPage != nil {
		a.openPage("/")
	}
}

// seen notes that the user is at the PC, as far as Clockwork can tell. After
// awayAfter or more without them, with a timer running, the timer is marked
// as having run while they were away, and seen returns true: it's time to ask
// what to do with that time.
//
// Once the window has said the user left, only a sign of the user themselves
// (returned) counts, not the PC being awake.
func (a *app) seen(now time.Time, returned bool) bool {
	a.mu.Lock()
	if a.activity.idle && !returned {
		a.mu.Unlock()
		return false
	}
	a.activity.idle = false
	a.loadActivity()
	last := a.activity.lastActive
	if !now.After(last) {
		a.mu.Unlock()
		return false
	}
	a.activity.lastActive = now
	away := !last.IsZero() && now.Sub(last) >= awayAfter
	if away {
		a.activity.back = now
	}
	a.mu.Unlock()
	a.store.SetMetaTime("last_active", now)

	if !away {
		return false
	}
	run, err := a.store.Running()
	if err != nil || run == nil {
		return false
	}
	from := last
	if from.Before(run.Start) {
		from = run.Start
	}
	if now.Sub(from) < awayAfter {
		return false
	}
	if err := a.store.SetAway(run.ID, from, now); err != nil {
		log.Printf("marking away time: %v", err)
		return false
	}
	log.Printf("away from %s to %s with %s running", from.Format(time.Kitchen), now.Format(time.Kitchen), run.Key)
	return true
}

// loadActivity reads the saved time the user was last active, once. a.mu
// must be held.
func (a *app) loadActivity() {
	if !a.activity.loaded {
		a.activity.lastActive, _ = a.store.MetaTime("last_active")
		a.activity.loaded = true
	}
}

// userLeft notes that the user has been away from the PC since from.
func (a *app) userLeft(from time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activity.idle {
		return // already known, and since earlier
	}
	a.loadActivity()
	a.activity.idle = true
	if from.Before(a.activity.back) {
		from = a.activity.back // that time has been asked about
	}
	if from.Sub(a.activity.lastActive) >= awayAfter {
		return // the PC has just woken up: they left before it slept
	}
	a.activity.lastActive = from
	a.store.SetMetaTime("last_active", from)
}

// userHere notes that the user has just done something in Clockwork, which
// can come before the window reports them back.
func (a *app) userHere() {
	a.mu.Lock()
	idle := a.activity.idle
	a.mu.Unlock()
	if idle {
		a.seen(a.now(), true)
	}
}

// handleActivity takes what the browser reports about the user, through its
// Idle Detection API: "idle" after awayAfter without keyboard or mouse input
// anywhere on the PC, "locked" when the screen locks, and "active" when they
// are back. If there is time away to ask about, the Clockwork window is
// brought up, or, when the user is already looking at Today, that page is
// told to show the question.
func (a *app) handleActivity(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	switch r.FormValue("state") {
	case "idle":
		a.userLeft(now.Add(-awayAfter))
	case "locked":
		a.userLeft(now)
	case "active":
		if !a.seen(now, true) {
			break
		}
		if r.FormValue("looking") == "1" {
			fmt.Fprint(w, "ask")
			return
		}
		if a.openPage != nil {
			a.openPage("/")
		}
	default:
		http.Error(w, "unknown state", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

// OtherDay reports whether the user left on an earlier day than they came
// back.
func (v awayView) OtherDay() bool {
	return !startOfDay(v.From.Local()).Equal(startOfDay(v.Until.Local()))
}

// CanStartNew reports whether the time away can go to another task: the
// timer still runs, there is an entry left before it for the new one to
// carry on from, and it began today, as startTime needs.
func (v awayView) CanStartNew() bool {
	return v.Running && !v.OtherDay() && v.Before() >= timelog.MinWorklog
}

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
// user left, drop the away time and carry on, stop and pick another task that
// has been going since then, or keep all of it.
func (a *app) handleAway(w http.ResponseWriter, r *http.Request) {
	next := "/"
	defer func() { http.Redirect(w, r, next, http.StatusSeeOther) }()
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	e, err := a.store.Get(id)
	if err != nil || !e.Away() {
		a.setFlash("ok", "That was already answered.")
		return
	}
	jc, _ := config.LoadJira()
	at := a.clockText(e.AwayFrom)
	switch r.FormValue("do") {
	case "stop", "new":
		stopped, err := a.store.StopAt(id, e.AwayFrom)
		if err != nil {
			a.setFlash("error", "Couldn't stop the timer: "+err.Error())
			return
		}
		msg := fmt.Sprintf("Stopped %s at %s. %s", e.Key, at, a.stoppedText(jc, stopped))
		if r.FormValue("do") == "new" && stopped.ID != 0 {
			msg += " Now pick what you've been on since " + at + "."
			next = fmt.Sprintf("/?after=%d", stopped.ID)
		}
		a.setFlash("ok", msg)
	case "skip":
		stopped, started, err := a.store.SkipAway(id)
		if err != nil {
			a.setFlash("error", "Couldn't change the timer: "+err.Error())
			return
		}
		a.setFlash("ok", fmt.Sprintf("%s Restarted %s from %s.", a.stoppedText(jc, stopped), started.Key, a.clockText(started.Start)))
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
