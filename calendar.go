package main

import (
	"net/http"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/calendar"
	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

type calendarPage struct {
	Version  string
	Day      time.Time
	DayValue string
	Prev     string
	Next     string // "" on today
	IsToday  bool
	NowSec   int // seconds since midnight; the page only uses it on today
	Hours    []int
	Blocks   []calendar.Block
	Tasks    []jira.Issue // for the add form's task list
	Total    time.Duration
	Problems []string
	Error    string
	Flash    flash

	// The add form, filled in and open again after a problem.
	Add        review.Form
	AddProblem string
}

func (a *app) calendarPageFor(d *reviewData) calendarPage {
	now := a.now()
	p := calendarPage{
		Version:  version,
		Day:      d.Day,
		DayValue: d.Day.Format("2006-01-02"),
		Prev:     d.Day.AddDate(0, 0, -1).Format("2006-01-02"),
		IsToday:  d.Day.Equal(startOfDay(now)),
		NowSec:   calendar.SecondOfDay(d.Day, now),
		Tasks:    d.Tasks,
		Total:    d.Total,
		Problems: d.Problems,
	}
	if !p.IsToday {
		p.Next = d.Day.AddDate(0, 0, 1).Format("2006-01-02")
	}
	for h := range 24 {
		p.Hours = append(p.Hours, h)
	}
	var entries []timelog.Entry
	for _, g := range d.Groups {
		entries = append(entries, g.Entries...)
	}
	p.Blocks = calendar.Build(d.Day, entries, d.Lookup.Issues, now)
	return p
}

// handleCalendar shows one day's entries on a timeline.
func (a *app) handleCalendar(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	day := parseDay(r.URL.Query().Get("day"), a.now())
	d, err := a.loadReview(jc, day)
	if err != nil {
		a.render(w, "calendar.html", calendarPage{Version: version, Day: day, Error: err.Error()})
		return
	}
	p := a.calendarPageFor(d)
	a.mu.Lock()
	p.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()
	a.render(w, "calendar.html", p)
}

// handleCalendarAdd adds an entry in an empty slot and logs it in Jira, with
// the same checks as adding time on the Review screen.
func (a *app) handleCalendarAdd(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	day := parseDay(r.PostForm.Get("day"), a.now())
	d, err := a.loadReview(jc, day)
	if err != nil {
		a.render(w, "calendar.html", calendarPage{Version: version, Day: day, Error: err.Error()})
		return
	}
	f := review.Form{
		AddKey:  r.PostForm.Get("add_task"),
		AddFrom: r.PostForm.Get("add_from"),
		AddTo:   r.PostForm.Get("add_to"),
	}
	actions, problems := review.Plan(d.Day, nil, f, d.Lookup, a.now())
	problem := problems["add"]
	if problem == "" && len(actions) == 0 {
		problem = "Pick a task for the time."
	}
	if problem != "" {
		p := a.calendarPageFor(d)
		p.Add, p.AddProblem = f, problem
		w.WriteHeader(http.StatusBadRequest)
		a.render(w, "calendar.html", p)
		return
	}
	kind := "ok"
	var said []string
	for _, l := range a.apply(jc, actions) {
		if !l.OK {
			kind = "error"
		}
		said = append(said, l.Text+".")
	}
	a.setFlash(kind, strings.Join(said, " "))
	http.Redirect(w, r, "/calendar?day="+d.Day.Format("2006-01-02"), http.StatusSeeOther)
}
