package main

import (
	"log"
	"net/http"
	"strconv"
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

	// Working hours are shaded when they are set in Settings. WorkFrom and
	// WorkTo are seconds since midnight, equal on a day off.
	HasHours         bool
	WorkFrom, WorkTo int
	// FitFrom and FitTo are what the working hours zoom shows: the usual
	// hours, on days off too.
	FitFrom, FitTo int

	// The add form, filled in and open again after a problem.
	Add        review.Form
	AddProblem string

	// The edit popup, likewise.
	Edit calendarEdit
}

// calendarEdit is what was typed in the edit popup, and what was wrong.
type calendarEdit struct {
	ID int64
	review.EntryEdit
	Problem string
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
	hours := a.workingHours()
	p.HasHours = hours.Set()
	p.WorkFrom, p.WorkTo = hours.On(d.Day)
	p.FitFrom, p.FitTo = hours.Span()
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
		AddKey:  taskField(r, "add_task"),
		AddFrom: clockField(r, "add_from"),
		AddTo:   clockField(r, "add_to"),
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
	a.setFlash(a.applyText(jc, actions))
	http.Redirect(w, r, "/calendar?day="+d.Day.Format("2006-01-02"), http.StatusSeeOther)
}

// handleCalendarEdit saves or deletes one entry from the popup, with the same
// checks as editing it on the Review screen.
func (a *app) handleCalendarEdit(w http.ResponseWriter, r *http.Request) {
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
	back := "/calendar?day=" + d.Day.Format("2006-01-02")
	id, _ := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
	found := false
	for _, g := range d.Groups {
		for _, e := range g.Entries {
			found = found || e.ID == id && !e.Away()
		}
	}
	if !found {
		a.setFlash("error", "That entry can't be changed here any more. Nothing was changed.")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	ed := review.EntryEdit{
		Start:  clockField(r, "start"),
		End:    clockField(r, "end"),
		Key:    taskField(r, "task"),
		Delete: r.PostForm.Get("delete") != "",
	}
	f := review.Form{Entries: map[int64]review.EntryEdit{id: ed}}
	actions, problems := review.Plan(d.Day, d.Groups, f, d.Lookup, a.now())
	for _, problem := range problems { // at most one: only one entry was sent
		p := a.calendarPageFor(d)
		p.Edit = calendarEdit{ID: id, EntryEdit: ed, Problem: problem}
		w.WriteHeader(http.StatusBadRequest)
		a.render(w, "calendar.html", p)
		return
	}
	if len(actions) > 0 {
		a.setFlash(a.applyText(jc, actions))
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// calendarUndo is the times an entry had before it was dragged, in seconds
// since midnight. A time that didn't change is "".
type calendarUndo struct {
	ID       int64
	Day      string
	From, To string
}

// handleCalendarMove changes an entry's start, end or both after it was
// dragged on the timeline, and its worklog in Jira with it. Only the times
// that changed are sent, so the other one keeps its exact value.
func (a *app) handleCalendarMove(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	day := startOfDay(parseDay(r.PostForm.Get("day"), a.now()))
	dayValue := day.Format("2006-01-02")
	defer http.Redirect(w, r, "/calendar?day="+dayValue, http.StatusSeeOther)

	id, _ := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
	e, err := a.store.Get(id)
	if err != nil || !startOfDay(e.Start.In(day.Location())).Equal(day) {
		a.setFlash("error", "That entry isn't on this day any more. Nothing was changed.")
		return
	}
	if e.Away() {
		a.setFlash("error", "Say what to do about the time you were away on Today first. Nothing was changed.")
		return
	}
	start, end := e.Start, e.End
	undo := &calendarUndo{ID: e.ID, Day: dayValue}
	if s, ok := secondsField(r, "from"); ok {
		start = atSecond(day, s)
		undo.From = strconv.Itoa(calendar.SecondOfDay(day, e.Start))
	}
	if s, ok := secondsField(r, "to"); ok && !e.Running() {
		end = atSecond(day, s)
		undo.To = strconv.Itoa(calendar.SecondOfDay(day, e.End))
	}
	if start.Equal(e.Start) && end.Equal(e.End) {
		return
	}
	if msg := review.CheckSpan(start, end, e.Running(), a.now()); msg != "" {
		a.setFlash("error", "Nothing was changed: "+msg+".")
		return
	}
	kind, text := a.applyText(jc, []review.Action{{
		Kind: review.Update, Entry: e, Key: e.Key, Summary: e.Summary, Start: start, End: end,
	}})
	a.mu.Lock()
	a.flash = flash{Kind: kind, Text: text}
	if kind == "ok" {
		a.flash.Undo = undo
	}
	a.mu.Unlock()
}

// applyText makes the changes and says what happened in one line.
func (a *app) applyText(jc config.Jira, actions []review.Action) (kind, text string) {
	kind = "ok"
	var said []string
	for _, l := range a.apply(jc, actions) {
		if !l.OK {
			kind = "error"
		}
		said = append(said, l.Text+".")
	}
	return kind, strings.Join(said, " ")
}

// secondsField reads a time of day in seconds since midnight.
func secondsField(r *http.Request, name string) (int, bool) {
	s, err := strconv.Atoi(r.PostForm.Get(name))
	return s, err == nil && s >= 0 && s <= 24*60*60
}

// atSecond is the time on day when the clock shows sec seconds past midnight.
func atSecond(day time.Time, sec int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, sec, 0, day.Location())
}

// workingHoursKey is where the time log's settings keep the working hours.
const workingHoursKey = "working_hours"

func (a *app) workingHours() calendar.Hours {
	s, err := a.store.Meta(workingHoursKey)
	if err != nil {
		log.Printf("reading working hours: %v", err)
		return calendar.Hours{}
	}
	h, err := calendar.DecodeHours(s)
	if err != nil {
		log.Print(err)
	}
	return h
}

// handleHoursSave saves the working hours from Settings.
func (a *app) handleHoursSave(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	days := map[int]bool{}
	for _, v := range r.PostForm["day"] {
		if d, err := strconv.Atoi(v); err == nil && d >= 0 && d <= 6 {
			days[d] = true
		}
	}
	from, to := clockField(r, "from"), clockField(r, "to")
	h, err := calendar.ParseHours(from, to, days)
	if err == nil {
		err = a.store.SetMeta(workingHoursKey, h.Encode())
	}
	if err != nil {
		p := a.setupPage()
		p.Error = err.Error()
		p.Hours = calendar.Hours{From: from, To: to, Days: days}
		w.WriteHeader(http.StatusBadRequest)
		a.render(w, "setup.html", p)
		return
	}
	if h.Set() {
		a.setFlash("ok", "Working hours saved.")
	} else {
		a.setFlash("ok", "Working hours turned off.")
	}
	http.Redirect(w, r, "/calendar", http.StatusSeeOther)
}

// weekday is one day's tick box in Settings.
type weekday struct {
	N    int
	Name string
	On   bool
}

// weekdays lists Monday to Sunday. Monday to Friday are ticked until working
// hours are set.
func weekdays(h calendar.Hours) []weekday {
	var out []weekday
	for i := 1; i <= 7; i++ {
		d := time.Weekday(i % 7)
		on := h.Days[int(d)]
		if h.Days == nil {
			on = i <= 5
		}
		out = append(out, weekday{N: int(d), Name: d.String()[:3], On: on})
	}
	return out
}
