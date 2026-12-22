package main

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/review"
)

// clockKey is where the time log's settings keep the time format: "12" for
// am and pm, anything else for 24-hour.
const clockKey = "clock"

// loadClock reads the time format chosen in Settings.
func (a *app) loadClock() {
	v, err := a.store.Meta(clockKey)
	if err != nil {
		log.Printf("reading the time format: %v", err)
	}
	a.clock12.Store(v == "12")
}

// clockText shows a time of day in the format chosen in Settings.
func (a *app) clockText(t time.Time) string {
	if a.clock12.Load() {
		return t.Local().Format("3:04 pm")
	}
	return review.Clock(t)
}

// clockValue shows a time from a form ("15:04") in the format chosen in
// Settings. Anything else is what the user typed, and is left alone.
func (a *app) clockValue(s string) string {
	t, err := time.Parse("15:04", s)
	if err != nil || !a.clock12.Load() {
		return s
	}
	return t.Format("3:04 pm")
}

// hourText labels an hour line on the calendar.
func (a *app) hourText(h int) string {
	if a.clock12.Load() {
		return time.Date(2000, 1, 1, h, 0, 0, 0, time.UTC).Format("3 pm")
	}
	return fmt.Sprintf("%02d:00", h)
}

// clockField reads a time box as "15:04". Text that isn't a time comes back
// as it was typed, for the checks to refuse and the form to show again.
func clockField(r *http.Request, name string) string {
	s := r.PostForm.Get(name)
	if c, ok := review.ParseClock(s); ok {
		return c
	}
	return s
}

// pickedKey is the issue key at the start of what a task box shows, such as
// "ENG-319 · Document it".
var pickedKey = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z0-9_]*-\d+)(?:\s|$)`)

// taskField reads a task box as an issue key, or as typed if it has none.
func taskField(r *http.Request, name string) string {
	s := r.PostForm.Get(name)
	if m := pickedKey.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return s
}

// handleClockSave switches between 24-hour and 12-hour times.
func (a *app) handleClockSave(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/setup", http.StatusSeeOther)
	v, name := "24", "24-hour"
	if r.FormValue("clock") == "12" {
		v, name = "12", "12-hour"
	}
	if err := a.store.SetMeta(clockKey, v); err != nil {
		a.setFlash("error", "Couldn't save the time format: "+err.Error())
		return
	}
	a.clock12.Store(v == "12")
	a.setFlash("ok", "Times now show in "+name+" format.")
}

// handleTimerStart changes when the running timer started, from the bar at
// the top of every page.
func (a *app) handleTimerStart(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, backTo(r), http.StatusSeeOther)
	r.ParseForm()
	run, err := a.store.Running()
	if err != nil {
		a.setFlash("error", "Couldn't read Clockwork's time log: "+err.Error())
		return
	}
	if run == nil || strconv.FormatInt(run.ID, 10) != r.PostForm.Get("id") {
		a.setFlash("error", "That timer isn't running any more. Nothing was changed.")
		return
	}
	if run.Away() {
		a.setFlash("error", "Say what to do about the time you were away on Today first. Nothing was changed.")
		return
	}
	typed := strings.TrimSpace(r.PostForm.Get("start"))
	c, ok := review.ParseClock(typed)
	if !ok {
		a.setFlash("error", fmt.Sprintf("Nothing was changed: %q isn't a time.", typed))
		return
	}
	if c == review.Clock(run.Start) {
		return // keep the seconds
	}
	t, _ := time.Parse("15:04", c)
	// The day it started on, which is yesterday for a timer left overnight.
	start := atSecond(run.Start.Local(), t.Hour()*3600+t.Minute()*60)
	if msg := review.CheckSpan(start, time.Time{}, true, a.now()); msg != "" {
		a.setFlash("error", "Nothing was changed: "+msg+".")
		return
	}
	jc, _ := config.LoadJira()
	a.setFlash(a.applyText(jc, []review.Action{{
		Kind: review.Update, Entry: *run, Key: run.Key, Summary: run.Summary, Start: start,
	}}))
}
