package main

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/today"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

// reviewData is everything the Review screen is built from.
type reviewData struct {
	Day       time.Time
	Groups    []review.Group
	Lookup    review.Lookup
	Workspace int64
	Total     time.Duration
	Problems  []string // things that went wrong while loading
	Week      review.Week
	Breakdown []review.Share
}

// loadReview reads the day's entries from Toggl Desktop and the matching
// Jira tasks. It is called for the form, the preview and the apply, so the
// plan is always checked against fresh data.
func (a *app) loadReview(jc config.Jira, day time.Time) (*reviewData, error) {
	now := a.now()
	start := startOfDay(day)
	end := start.AddDate(0, 0, 1)
	weekStart := review.WeekStart(start)
	snap, err := a.readDB(weekStart, now)
	if err != nil {
		return nil, fmt.Errorf("couldn't read Toggl Desktop's data: %s", dbErrorText(err))
	}
	a.adoptToken(snap.APIToken)
	var entries []toggldesktop.Entry
	for _, e := range snap.Entries {
		if !e.Start.Before(start) && e.Start.Before(end) {
			entries = append(entries, e)
		}
	}
	d := &reviewData{
		Day:       start,
		Groups:    review.Build(entries),
		Week:      review.BuildWeek(snap.Entries, weekStart, start, now),
		Workspace: snap.WorkspaceID,
		Lookup: review.Lookup{
			Candidates: map[string][]jira.Issue{},
			Epics:      map[string][]jira.Issue{},
			Issues:     map[string]jira.Issue{},
		},
	}
	jcl := a.newJira(jc)
	var keys []string
	for _, g := range d.Groups {
		d.Total += g.Total
		switch g.Kind {
		case review.Keyed:
			keys = append(keys, g.Key)
		case review.EP:
			epics, err := jcl.EpicsForEP(g.EP)
			if err != nil {
				d.Problems = append(d.Problems, fmt.Sprintf("Couldn't find the epics for EP-%d: %v", g.EP, err))
				continue
			}
			var mine []jira.Issue
			for _, e := range epics {
				// Keep epics titled with this EP, or linked to it without an EP title.
				if n := today.EPNumber(e.Summary); n == 0 || n == g.EP {
					mine = append(mine, e)
				}
			}
			d.Lookup.Epics[g.ID] = mine
			epicKeys := make([]string, len(mine))
			for i, e := range mine {
				epicKeys[i] = e.Key
			}
			tasks, err := jcl.OpenChildren(epicKeys)
			if err != nil {
				d.Problems = append(d.Problems, fmt.Sprintf("Couldn't load the tasks for EP-%d: %v", g.EP, err))
				continue
			}
			sortCandidates(tasks, jc)
			d.Lookup.Candidates[g.ID] = tasks
		}
	}
	if len(keys) > 0 {
		issues, err := jcl.IssuesByKey(keys)
		if err != nil {
			d.Problems = append(d.Problems, "Couldn't look up the tagged tasks: "+err.Error())
		}
		for _, is := range issues {
			d.Lookup.Issues[is.Key] = is
		}
	}
	d.Breakdown = review.Breakdown(d.Groups)
	return d, nil
}

// sortCandidates puts the user's own tasks first, In Progress before the
// rest, so the likely pick is near the top of the list.
func sortCandidates(tasks []jira.Issue, jc config.Jira) {
	mineFirst := func(t jira.Issue) int {
		if t.Assignee == "" {
			return 1
		}
		return 0
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		if ra, rb := today.StatusRank(a.Status), today.StatusRank(b.Status); ra != rb {
			return ra < rb
		}
		if mineFirst(a) != mineFirst(b) {
			return mineFirst(a) < mineFirst(b)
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

func choicesFrom(r *http.Request) map[string]review.Choice {
	out := map[string]review.Choice{}
	for k := range r.PostForm {
		for _, prefix := range []string{"task:", "status:"} {
			if id, ok := strings.CutPrefix(k, prefix); ok {
				out[id] = review.Choice{
					Task:   r.PostForm.Get("task:" + id),
					Title:  r.PostForm.Get("title:" + id),
					Epic:   r.PostForm.Get("epic:" + id),
					Status: r.PostForm.Get("status:" + id),
				}
			}
		}
	}
	return out
}

// --- Pages -------------------------------------------------------------------

type reviewPage struct {
	Version  string
	Data     *reviewData
	Choices  map[string]review.Choice
	Problems map[string]string
	Error    string
	JiraURL  func(string) string
	Statuses []string
	Prev     string
	Next     string
	DayValue string
	IsToday  bool
	Flash    flash
	Mine     string // the signed-in user's Jira display name, for "(you)"
}

func (a *app) reviewPageFor(jc config.Jira, d *reviewData) reviewPage {
	now := a.now()
	p := reviewPage{
		Version:  version,
		Data:     d,
		Choices:  map[string]review.Choice{},
		Problems: map[string]string{},
		JiraURL:  a.newJira(jc).URL,
		Statuses: review.Statuses,
		DayValue: d.Day.Format("2006-01-02"),
		Prev:     d.Day.AddDate(0, 0, -1).Format("2006-01-02"),
		IsToday:  d.Day.Equal(startOfDay(now)),
	}
	if !p.IsToday {
		p.Next = d.Day.AddDate(0, 0, 1).Format("2006-01-02")
	}
	// Suggest the user's one In Progress task when there's exactly one.
	for _, g := range d.Groups {
		if g.Kind != review.EP || len(g.Taggable) == 0 {
			continue
		}
		var pick []string
		for _, t := range d.Lookup.Candidates[g.ID] {
			if t.Assignee != "" && strings.EqualFold(t.Status, "In Progress") && a.isMe(jc, t.Assignee) {
				pick = append(pick, t.Key)
			}
		}
		if len(pick) == 1 {
			p.Choices[g.ID] = review.Choice{Task: pick[0]}
		}
	}
	p.Mine = a.myName(jc)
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
	p := a.reviewPageFor(jc, d)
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
	TogglCall int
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
	choices := choicesFrom(r)
	if r.PostForm.Get("edit") != "" {
		// "Change answers" from the preview: show the form with them filled in.
		p := a.reviewPageFor(jc, d)
		p.Choices = choices
		a.render(w, "review.html", p)
		return
	}
	actions, problems := review.Plan(d.Groups, choices, d.Lookup)
	if len(problems) > 0 || len(actions) == 0 {
		p := a.reviewPageFor(jc, d)
		p.Choices, p.Problems = choices, problems
		if len(problems) == 0 {
			p.Error = "Nothing to change yet. Pick a task or a status for at least one group."
		} else {
			p.Error = "Some answers need fixing. See the highlighted groups below."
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
		TogglCall: review.TogglCalls(actions),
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
	actions, problems := review.Plan(d.Groups, choicesFrom(r), d.Lookup)
	if len(problems) > 0 {
		// Something changed since the preview (e.g. a task was closed).
		p := a.reviewPageFor(jc, d)
		p.Choices, p.Problems = choicesFrom(r), problems
		p.Error = "Nothing was changed: something moved on since the preview. Check the highlighted groups."
		w.WriteHeader(http.StatusConflict)
		a.render(w, "review.html", p)
		return
	}
	lines := a.apply(jc, d.Workspace, actions)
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

// apply makes the changes in order: create tasks, move statuses, then tag
// Toggl entries. A failed Jira step skips the Toggl tagging that depends
// on it, so entries are never tagged with a key that doesn't exist.
func (a *app) apply(jc config.Jira, workspace int64, actions []review.Action) []resultLine {
	jcl := a.newJira(jc)
	created := map[string]string{} // group id -> new key
	failedGroup := map[string]bool{}
	var lines []resultLine
	for _, act := range actions {
		key := act.Key
		if key == "" {
			key = created[act.GroupID]
		}
		switch act.Kind {
		case review.Create:
			k, err := jcl.CreateTask(act.Epic, act.Title)
			if err != nil {
				failedGroup[act.GroupID] = true
				lines = append(lines, resultLine{Text: fmt.Sprintf("Couldn't create \"%s\" under %s: %v", act.Title, act.Epic.Key, err)})
				continue
			}
			created[act.GroupID] = k
			lines = append(lines, resultLine{OK: true, Key: k, Text: fmt.Sprintf("Created %s \"%s\" under %s", k, act.Title, act.Epic.Key)})

		case review.Transition:
			if key == "" || failedGroup[act.GroupID] {
				lines = append(lines, resultLine{Text: fmt.Sprintf("Skipped moving \"%s\" to %s because the task wasn't created", act.Title, act.Status)})
				continue
			}
			ok, err := jcl.TransitionTo(key, act.Project, act.Status)
			switch {
			case err != nil:
				lines = append(lines, resultLine{Key: key, Text: fmt.Sprintf("Couldn't move %s to %s: %v", key, act.Status, err)})
			case !ok:
				lines = append(lines, resultLine{Key: key, Text: fmt.Sprintf("Couldn't move %s to %s: Jira has no transition to that status from %s", key, act.Status, act.From)})
			default:
				from := act.From
				if from == "" {
					from = "To Do"
				}
				lines = append(lines, resultLine{OK: true, Key: key, Text: fmt.Sprintf("Moved %s from %s to %s", key, from, act.Status)})
			}

		case review.Tag:
			if key == "" || failedGroup[act.GroupID] {
				lines = append(lines, resultLine{Text: fmt.Sprintf("Skipped tagging %d Toggl entries because the task wasn't created", len(act.EntryIDs))})
				continue
			}
			desc := strings.ReplaceAll(act.NewDesc, review.KeyPlaceholder, key)
			tg, err := a.togglClient()
			if err != nil {
				lines = append(lines, resultLine{Key: key, Text: "Couldn't tag Toggl entries: " + err.Error()})
				continue
			}
			failed, err := tg.SetDescription(workspace, act.EntryIDs, desc)
			ok := len(act.EntryIDs) - len(failed)
			if ok > 0 {
				lines = append(lines, resultLine{OK: true, Key: key, Text: fmt.Sprintf("Tagged %s of Toggl time as \"%s\"", entriesText(ok, act.Duration, len(act.EntryIDs)), desc)})
			}
			if len(failed) > 0 {
				msg := ""
				for _, m := range failed {
					msg = m
					break
				}
				if err != nil {
					msg = err.Error()
				}
				lines = append(lines, resultLine{Key: key, Text: fmt.Sprintf("Couldn't tag %d Toggl entries as \"%s\": %s", len(failed), desc, msg)})
			}
		}
	}
	return lines
}

func entriesText(ok int, d time.Duration, total int) string {
	if ok == total {
		return fmt.Sprintf("%s (%d %s)", formatDuration(d), ok, plural(ok, "entry", "entries"))
	}
	return fmt.Sprintf("%d %s", ok, plural(ok, "entry", "entries"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// isMe reports whether a Jira display name is the signed-in user's.
func (a *app) isMe(jc config.Jira, name string) bool {
	me := a.myName(jc)
	return me != "" && me == name
}

// myName returns (and remembers) the signed-in user's Jira display name.
func (a *app) myName(jc config.Jira) string {
	a.mu.Lock()
	name := a.me
	a.mu.Unlock()
	if name != "" {
		return name
	}
	name, err := a.newJira(jc).Myself()
	if err != nil {
		return ""
	}
	a.mu.Lock()
	a.me = name
	a.mu.Unlock()
	return name
}
