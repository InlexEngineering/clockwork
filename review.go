package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// reviewData is everything the Review screen is built from.
type reviewData struct {
	Day       time.Time
	Groups    []review.Group
	Lookup    review.Lookup
	Tasks     []jira.Issue // tasks time can be moved to or added on, for the pickers
	Total     time.Duration
	Problems  []string // things that went wrong while loading
	Week      review.Week
	Breakdown []review.Share
}

// loadReview reads the day's entries from Clockwork's time log and the
// matching Jira tasks. It is called for the form, the preview and the
// apply, so the plan is always checked against fresh data.
func (a *app) loadReview(jc config.Jira, day time.Time) (*reviewData, error) {
	now := a.now()
	start := startOfDay(day)
	end := start.AddDate(0, 0, 1)
	weekStart := review.WeekStart(start)
	a.syncEntries(jc, weekStart, weekStart.AddDate(0, 0, 7))
	week, err := a.store.Entries(weekStart, weekStart.AddDate(0, 0, 7))
	if err != nil {
		return nil, fmt.Errorf("couldn't read Clockwork's time log: %v", err)
	}
	dayEntries, err := a.store.Entries(start, end)
	if err != nil {
		return nil, fmt.Errorf("couldn't read Clockwork's time log: %v", err)
	}
	d := &reviewData{
		Day:    start,
		Groups: review.Build(dayEntries, now),
		Week:   review.BuildWeek(week, weekStart, start, now),
		Lookup: review.Lookup{Issues: map[string]jira.Issue{}, ClockText: a.clockText},
	}
	var keys []string
	for _, g := range d.Groups {
		d.Total += g.Total
		keys = append(keys, g.Key)
	}
	if len(keys) > 0 {
		issues, err := a.newJira(jc).IssuesByKey(keys)
		if err != nil {
			d.Problems = append(d.Problems, "Couldn't look up the day's tasks in Jira: "+err.Error())
		}
		for _, is := range issues {
			d.Lookup.Issues[is.Key] = is
		}
	}
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		d.Problems = append(d.Problems, "Couldn't load your open tasks: "+err.Error())
	}
	for _, is := range mine {
		if is.IsEpic || is.ProjectKey == jira.ProtectedProject {
			continue
		}
		if _, ok := d.Lookup.Issues[is.Key]; !ok {
			d.Lookup.Issues[is.Key] = is
		}
	}
	for _, is := range d.Lookup.Issues {
		if !is.IsEpic && !is.IsSubtask && is.ProjectKey != jira.ProtectedProject {
			d.Tasks = append(d.Tasks, is)
		}
	}
	sortCandidates(d.Tasks)
	d.Breakdown = review.Breakdown(d.Groups)
	return d, nil
}

// sortCandidates puts In Progress tasks first, then by key, so the likely
// pick is near the top of the list.
func sortCandidates(tasks []jira.Issue) {
	sort.SliceStable(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		if ra, rb := today.StatusRank(a.Status), today.StatusRank(b.Status); ra != rb {
			return ra < rb
		}
		return a.Key < b.Key
	})
}

func parseDay(s string, now time.Time) time.Time {
	if t, err := time.ParseInLocation("2006-01-02", s, now.Location()); err == nil && !t.After(now) {
		return t
	}
	return startOfDay(now)
}

// formFrom reads the Review form: per entry start:<id>, end:<id>, task:<id>
// and del:<id>; per task status:<KEY>; and add_task, add_from, add_to.
func formFrom(r *http.Request) review.Form {
	f := review.Form{
		Entries: map[int64]review.EntryEdit{},
		Status:  map[string]string{},
		AddKey:  taskField(r, "add_task"),
		AddFrom: clockField(r, "add_from"),
		AddTo:   clockField(r, "add_to"),
	}
	for k := range r.PostForm {
		if key, ok := strings.CutPrefix(k, "status:"); ok {
			f.Status[strings.ToUpper(key)] = r.PostForm.Get(k)
			continue
		}
		for _, prefix := range []string{"start:", "end:", "task:", "del:"} {
			idText, ok := strings.CutPrefix(k, prefix)
			if !ok {
				continue
			}
			id, err := strconv.ParseInt(idText, 10, 64)
			if err != nil {
				continue
			}
			f.Entries[id] = review.EntryEdit{
				Start:  clockField(r, "start:"+idText),
				End:    clockField(r, "end:"+idText),
				Key:    taskField(r, "task:"+idText),
				Delete: r.PostForm.Get("del:"+idText) != "",
			}
		}
	}
	return f
}

// --- Pages -------------------------------------------------------------------

// rowView is what one entry's row on the form shows.
type rowView struct {
	Start, End, Key string
	Delete          bool
}

type reviewPage struct {
	Version  string
	Data     *reviewData
	Rows     map[int64]rowView
	Status   map[string]string // task key -> chosen status
	Form     review.Form
	Problems map[string]string
	Error    string
	JiraURL  func(string) string
	Statuses []string
	Prev     string
	Next     string
	DayValue string
	IsToday  bool
	Flash    flash
	Now      time.Time

	RunningKey string // the task the timer is on, which needs no Resume
}

// reviewPageFor builds the page, filled in from the form if there is one
// (after a problem, or "Change answers" on the preview).
func (a *app) reviewPageFor(jc config.Jira, d *reviewData, f *review.Form) reviewPage {
	now := a.now()
	p := reviewPage{
		Version:  version,
		Data:     d,
		Rows:     map[int64]rowView{},
		Status:   map[string]string{},
		Problems: map[string]string{},
		JiraURL:  a.newJira(jc).URL,
		Statuses: review.Statuses,
		DayValue: d.Day.Format("2006-01-02"),
		Prev:     d.Day.AddDate(0, 0, -1).Format("2006-01-02"),
		IsToday:  d.Day.Equal(startOfDay(now)),
		Now:      now,
	}
	if run := a.runningTimer(); run != nil {
		p.RunningKey = run.Key
	}

	if !p.IsToday {
		p.Next = d.Day.AddDate(0, 0, 1).Format("2006-01-02")
	}
	for _, g := range d.Groups {
		for _, e := range g.Entries {
			row := rowView{Start: review.Clock(e.Start), Key: e.Key}
			if !e.Running() {
				row.End = review.Clock(e.End)
			}
			if f != nil {
				if ed, ok := f.Entries[e.ID]; ok {
					row = rowView{Start: ed.Start, End: ed.End, Key: ed.Key, Delete: ed.Delete}
				}
			}
			p.Rows[e.ID] = row
		}
	}
	if f != nil {
		p.Form = *f
		p.Status = f.Status
	}
	return p
}

func (a *app) handleReview(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	day := parseDay(r.URL.Query().Get("day"), a.now())
	d, err := a.loadReview(jc, day)
	if err != nil {
		a.render(w, "review.html", reviewPage{Version: version, Error: err.Error(), Data: &reviewData{Day: day}})
		return
	}
	p := a.reviewPageFor(jc, d, nil)
	a.mu.Lock()
	p.Flash, a.flash = a.flash, flash{}
	a.mu.Unlock()
	a.render(w, "review.html", p)
}

type previewPage struct {
	Version   string
	Day       string
	DayLabel  string
	Actions   []review.Action
	Hidden    url.Values
	JiraCalls int
	JiraURL   func(string) string
}

func (a *app) handleReviewPreview(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	day := parseDay(r.PostForm.Get("day"), a.now())
	d, err := a.loadReview(jc, day)
	if err != nil {
		a.render(w, "review.html", reviewPage{Version: version, Error: err.Error(), Data: &reviewData{Day: day}})
		return
	}
	f := formFrom(r)
	if r.PostForm.Get("edit") != "" {
		// "Change answers" from the preview: show the form with them filled in.
		a.render(w, "review.html", a.reviewPageFor(jc, d, &f))
		return
	}
	actions, problems := review.Plan(d.Day, d.Groups, f, d.Lookup, a.now())
	if len(problems) > 0 || len(actions) == 0 {
		p := a.reviewPageFor(jc, d, &f)
		p.Problems = problems
		if len(problems) == 0 {
			p.Error = "Nothing to change yet. Edit a time, move or delete an entry, add time, or pick a status."
		} else {
			p.Error = "Some changes need fixing. See the highlighted parts below."
		}
		w.WriteHeader(http.StatusBadRequest)
		a.render(w, "review.html", p)
		return
	}
	a.render(w, "preview.html", previewPage{
		Version:   version,
		Day:       d.Day.Format("2006-01-02"),
		DayLabel:  d.Day.Format("Monday 2 January"),
		Actions:   actions,
		Hidden:    r.PostForm,
		JiraCalls: review.JiraCalls(actions),
		JiraURL:   a.newJira(jc).URL,
	})
}

type resultLine struct {
	OK   bool
	Text string
	Key  string
}

type resultPage struct {
	Version  string
	Day      string
	Lines    []resultLine
	JiraURL  func(string) string
	Failures int
}

func (a *app) handleReviewApply(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	day := parseDay(r.PostForm.Get("day"), a.now())
	d, err := a.loadReview(jc, day)
	if err != nil {
		a.render(w, "review.html", reviewPage{Version: version, Error: err.Error(), Data: &reviewData{Day: day}})
		return
	}
	f := formFrom(r)
	actions, problems := review.Plan(d.Day, d.Groups, f, d.Lookup, a.now())
	if len(problems) > 0 {
		// Something changed since the preview (e.g. a task was closed).
		p := a.reviewPageFor(jc, d, &f)
		p.Problems = problems
		p.Error = "Nothing was changed: something moved on since the preview. Check the highlighted parts."
		w.WriteHeader(http.StatusConflict)
		a.render(w, "review.html", p)
		return
	}
	lines := a.apply(jc, actions)
	res := resultPage{Version: version, Day: d.Day.Format("2006-01-02"), Lines: lines, JiraURL: a.newJira(jc).URL}
	for _, l := range lines {
		if !l.OK {
			res.Failures++
		}
	}
	a.mu.Lock()
	a.issues = nil // statuses changed: reload the Today screen's tasks
	a.mu.Unlock()
	a.render(w, "applied.html", res)
}

// apply makes the changes in order: entries first (keeping Jira's worklogs
// in step), then statuses. An entry whose worklog can't be changed in Jira
// is left as it was, so the two never disagree.
func (a *app) apply(jc config.Jira, actions []review.Action) []resultLine {
	a.jiraTimeChanged()
	defer a.jiraTimeChanged()
	jcl := a.newJira(jc)
	var lines []resultLine
	fail := func(key, format string, args ...any) {
		lines = append(lines, resultLine{Key: key, Text: fmt.Sprintf(format, args...)})
	}
	ok := func(key, format string, args ...any) {
		lines = append(lines, resultLine{OK: true, Key: key, Text: fmt.Sprintf(format, args...)})
	}
	resend := false
	for _, act := range actions {
		e := act.Entry
		when := a.clockText(e.Start)
		switch act.Kind {
		case review.Update:
			sent := e.WorklogID != ""
			switch {
			case sent && act.Moved():
				// If it's gone, another computer may have moved it already,
				// and logging it again here would count the time twice.
				if err := jcl.DeleteWorklog(e.Key, e.WorklogID); err != nil {
					fail(e.Key, "Couldn't move the %s entry off %s: %v", when, e.Key, err)
					continue
				}
				a.store.ClearWorklog(e.ID)
				resend = true
			case sent:
				if err := jcl.UpdateWorklog(e.Key, e.WorklogID, act.Start, act.Duration()); err != nil {
					fail(e.Key, "Couldn't change the %s entry on %s: %v", when, e.Key, err)
					continue
				}
			default:
				resend = resend || !e.Running()
			}
			if err := a.store.Update(e.ID, act.Key, act.Summary, act.Start, act.End); err != nil {
				fail(act.Key, "Couldn't save the %s entry: %v", when, err)
				continue
			}
			span := a.clockText(act.Start) + "–" + a.clockText(act.End)
			if act.End.IsZero() {
				span = "from " + a.clockText(act.Start)
			}
			if act.End.IsZero() && !act.Moved() {
				ok(act.Key, "Changed the running timer on %s to start at %s", e.Key, a.clockText(act.Start))
			} else if act.Moved() {
				ok(act.Key, "Moved the %s entry from %s to %s (%s)", when, e.Key, act.Key, span)
			} else {
				ok(act.Key, "Changed the %s entry on %s to %s", when, e.Key, span)
			}

		case review.Delete:
			if e.WorklogID != "" {
				if err := jcl.DeleteWorklog(e.Key, e.WorklogID); err != nil && !errors.Is(err, jira.ErrWorklogGone) {
					fail(e.Key, "Couldn't delete the %s worklog on %s: %v", when, e.Key, err)
					continue
				}
			}
			if err := a.store.Delete(e.ID); err != nil {
				fail(e.Key, "Couldn't delete the %s entry: %v", when, err)
				continue
			}
			ok(e.Key, "Deleted the %s entry on %s (%s)", when, e.Key, formatDuration(e.Duration(e.End)))

		case review.Add:
			if _, err := a.store.Add(act.Key, act.Summary, act.Start, act.End); err != nil {
				fail(act.Key, "Couldn't add the time on %s: %v", act.Key, err)
				continue
			}
			resend = true
			ok(act.Key, "Added %s on %s (%s–%s)", formatDuration(act.Duration()), act.Key, a.clockText(act.Start), a.clockText(act.End))

		case review.Transition:
			moved, err := jcl.TransitionTo(act.Key, act.Project, act.Status)
			switch {
			case err != nil:
				fail(act.Key, "Couldn't move %s to %s: %v", act.Key, act.Status, err)
			case !moved:
				fail(act.Key, "Couldn't move %s to %s: Jira has no transition to that status from %s", act.Key, act.Status, act.From)
			default:
				ok(act.Key, "Moved %s from %s to %s", act.Key, act.From, act.Status)
			}
		}
	}
	if resend {
		sent, failed := a.sendWorklogs(jc)
		if sent > 0 {
			ok("", "Logged %d %s in Jira", sent, plural(sent, "entry", "entries"))
		}
		if failed > 0 {
			fail("", "%d %s couldn't be logged in Jira yet; Clockwork will keep trying", failed, plural(failed, "entry", "entries"))
		}
	}
	return lines
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
