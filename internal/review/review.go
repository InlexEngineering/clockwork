// Package review builds the end-of-day Review screen: a day's time entries
// grouped by Jira task, and the plan of changes that follows from the
// user's edits: fixed start and end times, time moved to another task,
// entries deleted or added, and task statuses.
package review

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

// Statuses the user can move a task to from the Review screen.
var Statuses = []string{"In Progress", "On Hold", "Done"}

// Group is one task's time on the day.
type Group struct {
	ID      string // stable form id, e.g. "key-eng-319"
	Key     string
	Title   string // "<KEY> <summary>", for the breakdown
	Summary string // the task's title when it was tracked
	Entries []timelog.Entry
	Total   time.Duration
	Running bool // includes the running entry
}

// GroupID is the page id of a task's group.
func GroupID(key string) string { return "key-" + strings.ToLower(key) }

// Build groups one day's entries by task, in the order the tasks were first
// worked on that day.
func Build(entries []timelog.Entry, now time.Time) []Group {
	sorted := append([]timelog.Entry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start.Before(sorted[j].Start) })
	byKey := map[string]*Group{}
	var order []string
	for _, e := range sorted {
		g, ok := byKey[e.Key]
		if !ok {
			g = &Group{ID: GroupID(e.Key), Key: e.Key, Summary: e.Summary}
			byKey[e.Key] = g
			order = append(order, e.Key)
		}
		if g.Summary == "" {
			g.Summary = e.Summary
		}
		g.Entries = append(g.Entries, e)
		g.Total += e.Duration(now)
		g.Running = g.Running || e.Running()
	}
	out := make([]Group, 0, len(order))
	for _, k := range order {
		g := byKey[k]
		g.Title = strings.TrimSpace(g.Key + " " + g.Summary)
		out = append(out, *g)
	}
	return out
}

// Lookup is the Jira data the plan is checked against.
type Lookup struct {
	// Issues holds the day's tasks and the tasks time can be moved to or
	// added on, by key.
	Issues map[string]jira.Issue
	// ClockText shows a time of day in a problem; Clock if nil.
	ClockText func(time.Time) string
}

// EntryEdit is what the form says about one entry.
type EntryEdit struct {
	Start  string // "15:04"
	End    string // "15:04"; ignored for a running entry
	Key    string // the task the time is on
	Delete bool
}

// Form is everything the user filled in on the Review screen.
type Form struct {
	Entries map[int64]EntryEdit
	Status  map[string]string // task key -> new status ("" = no change)
	AddKey  string            // add time: task key ("" = none)
	AddFrom string            // "15:04"
	AddTo   string            // "15:04"
}

// Action kinds.
const (
	Update     = "update"     // change an entry's times or task
	Delete     = "delete"     // remove an entry (and its worklog)
	Add        = "add"        // add an entry that wasn't tracked
	Transition = "transition" // move a task to a new status
)

// Action is one change Apply will make.
type Action struct {
	Kind    string
	GroupID string
	Entry   timelog.Entry // Update and Delete: the entry as it is now
	Key     string        // the task: where the time goes, or the one to move
	Summary string        // the task's title
	Start   time.Time     // Update and Add
	End     time.Time     // Update and Add (zero for a running entry)
	Project string        // Transition
	From    string        // Transition: current status
	Status  string        // Transition: target status
}

// Duration is the time an Update or Add action leaves on its task.
func (a Action) Duration() time.Duration {
	if a.End.IsZero() {
		return 0
	}
	return a.End.Sub(a.Start)
}

// Moved reports whether an Update puts the time on another task.
func (a Action) Moved() bool { return a.Kind == Update && a.Key != a.Entry.Key }

// Clock formats a time the way the form holds it.
func Clock(t time.Time) string { return t.Local().Format("15:04") }

// Plan turns the form into the list of changes, checking each one against
// the day's entries and Jira. Problems are returned per group id ("add" for
// the add-time row). Entry changes come first, then status changes.
func Plan(day time.Time, groups []Group, f Form, lk Lookup, now time.Time) ([]Action, map[string]string) {
	var edits, moves []Action
	clockText := lk.ClockText
	if clockText == nil {
		clockText = Clock
	}
	problems := map[string]string{}
	bad := func(id, msg string) {
		if problems[id] == "" {
			problems[id] = msg
		}
	}
	for _, g := range groups {
		for _, e := range g.Entries {
			ed, ok := f.Entries[e.ID]
			if !ok {
				continue
			}
			if e.Away() {
				continue // answered on the Today screen first
			}
			if ed.Delete {
				if e.Running() {
					bad(g.ID, "Stop the timer before deleting its entry.")
					continue
				}
				edits = append(edits, Action{Kind: Delete, GroupID: g.ID, Entry: e, Key: e.Key, Summary: e.Summary})
				continue
			}
			start, end := e.Start, e.End
			changed := false
			if ed.Start != "" && ed.Start != Clock(e.Start) {
				t, err := at(day, ed.Start)
				if err != nil {
					bad(g.ID, err.Error())
					continue
				}
				start, changed = t, true
			}
			if !e.Running() && ed.End != "" && ed.End != Clock(e.End) {
				t, err := at(day, ed.End)
				if err != nil {
					bad(g.ID, err.Error())
					continue
				}
				end, changed = t, true
			}
			key, summary := e.Key, e.Summary
			if k := strings.ToUpper(strings.TrimSpace(ed.Key)); k != "" && k != e.Key {
				is, ok := lk.Issues[k]
				if !ok || is.IsEpic || is.IsSubtask || is.ProjectKey == jira.ProtectedProject {
					bad(g.ID, k+" isn't one of the tasks time can go on.")
					continue
				}
				key, summary, changed = k, is.Summary, true
			}
			if !changed {
				continue
			}
			if msg := CheckSpan(start, end, e.Running(), now); msg != "" {
				bad(g.ID, fmt.Sprintf("%s: %s", clockText(e.Start), msg))
				continue
			}
			edits = append(edits, Action{Kind: Update, GroupID: g.ID, Entry: e, Key: key, Summary: summary, Start: start, End: end})
		}
	}

	if k := strings.ToUpper(strings.TrimSpace(f.AddKey)); k != "" {
		is, ok := lk.Issues[k]
		switch {
		case !ok || is.IsEpic || is.IsSubtask || is.ProjectKey == jira.ProtectedProject:
			bad("add", k+" isn't one of the tasks time can go on.")
		default:
			start, err1 := at(day, f.AddFrom)
			end, err2 := at(day, f.AddTo)
			switch {
			case err1 != nil || err2 != nil:
				bad("add", "Give the time a start and an end.")
			default:
				if msg := CheckSpan(start, end, false, now); msg != "" {
					bad("add", msg)
				} else {
					edits = append(edits, Action{Kind: Add, GroupID: "add", Key: k, Summary: is.Summary, Start: start, End: end})
				}
			}
		}
	}

	keys := make([]string, 0, len(f.Status))
	for k := range f.Status {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		st := f.Status[k]
		if st == "" {
			continue
		}
		id := GroupID(k)
		if !validStatus(st) {
			bad(id, "Pick a status from the list.")
			continue
		}
		is, ok := lk.Issues[k]
		if !ok {
			bad(id, k+" couldn't be found in Jira.")
			continue
		}
		if is.ProjectKey == jira.ProtectedProject {
			bad(id, "Issues in project EP are never changed.")
			continue
		}
		if strings.EqualFold(is.Status, st) {
			continue
		}
		moves = append(moves, Action{Kind: Transition, GroupID: id, Key: k, Summary: is.Summary, Project: is.ProjectKey, From: is.Status, Status: st})
	}
	return append(edits, moves...), problems
}

// at reads "15:04" as a time on day.
func at(day time.Time, clock string) (time.Time, error) {
	t, err := time.ParseInLocation("15:04", strings.TrimSpace(clock), day.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("%q isn't a time", clock)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location()), nil
}

// CheckSpan says what's wrong with a start and end, or "".
func CheckSpan(start, end time.Time, running bool, now time.Time) string {
	if start.After(now) {
		return "it can't start in the future"
	}
	if running {
		return ""
	}
	if end.After(now.Add(time.Minute)) {
		return "it can't end in the future"
	}
	if end.Sub(start) < timelog.MinWorklog {
		return "it must end at least a minute after it starts"
	}
	return ""
}

func validStatus(s string) bool {
	for _, v := range Statuses {
		if v == s {
			return true
		}
	}
	return false
}

// JiraCalls is roughly how many Jira calls applying the plan makes: one per
// status change and one or two per entry change.
func JiraCalls(actions []Action) int {
	n := 0
	for _, a := range actions {
		switch {
		case a.Kind == Transition:
			n += 2
		case a.Moved() && a.Entry.WorklogID != "":
			n += 2
		default:
			n++
		}
	}
	return n
}
