// Package stale finds the user's In Progress Jira tasks that have had no time
// tracked against them recently, from the user's Jira worklogs and
// Clockwork's own time log.
package stale

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

// DayChoices are the thresholds the Stale page offers.
var DayChoices = []int{7, 14, 30}

// DefaultDays is how long a task can go without tracked time before it
// counts as stale.
const DefaultDays = 14

// ActiveStatus is the only status a task can go quiet in.
const ActiveStatus = "In Progress"

// HoldStatus is the status stale tasks are moved to.
const HoldStatus = "On Hold"

// Item is one stale task.
type Item struct {
	Issue       jira.Issue
	LastTracked time.Time // zero if no time was tracked since the history starts
	Context     string    // the task's epic, if any
}

// Group is the stale tasks under one epic (or none).
type Group struct {
	ID    string
	Title string
	Items []Item
}

// Screen is everything the Stale page shows.
type Screen struct {
	Days        int
	Items       []Item
	Groups      []Group   // Items grouped by epic, the group with the stalest task first
	HistoryFrom time.Time // the oldest entry read; "never tracked" means not since then
	Checked     int       // In Progress tasks that were considered
}

// Merge combines several "last tracked" maps, keeping the latest time for
// each key.
func Merge(maps ...map[string]time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for _, m := range maps {
		for k, t := range m {
			if t.After(out[k]) {
				out[k] = t
			}
		}
	}
	return out
}

// Quietable reports whether a task can go quiet: only one that is meant to
// be worked on now. To Do, Up Next and the like are waiting their turn.
func Quietable(is jira.Issue) bool {
	return strings.EqualFold(is.Status, ActiveStatus) && is.StatusCategory != "done" &&
		!is.IsEpic && !is.Standing() && is.ProjectKey != jira.ProtectedProject
}

// Build lists the issues that are In Progress, not epics, not being tracked right now, older
// than the threshold (when Jira says when they were created), and with no time tracked against them within it. The ones
// left alone longest come first.
//
// last holds when each task key last had time tracked, as far back as
// historyFrom.
func Build(issues []jira.Issue, last map[string]time.Time, historyFrom time.Time, runningKey string, now time.Time, days int) Screen {
	s := Screen{Days: days, HistoryFrom: historyFrom}
	cutoff := now.AddDate(0, 0, -days)
	for _, is := range issues {
		if !Quietable(is) {
			continue
		}
		s.Checked++
		if is.Key == runningKey {
			continue
		}
		if !is.Created.IsZero() && is.Created.After(cutoff) {
			continue
		}
		lt := last[is.Key]
		if lt.After(cutoff) {
			continue
		}
		it := Item{Issue: is, LastTracked: lt}
		if is.ParentIsEpic {
			it.Context = is.ParentSummary
		}
		s.Items = append(s.Items, it)
	}
	sort.SliceStable(s.Items, func(i, j int) bool {
		a, b := s.Items[i], s.Items[j]
		if !a.LastTracked.Equal(b.LastTracked) {
			return a.LastTracked.Before(b.LastTracked) // never tracked (zero) first
		}
		return a.Issue.Created.Before(b.Issue.Created)
	})
	s.Groups = group(s.Items)
	return s
}

// group puts items under their epic, keeping the items' order, and orders
// groups by their stalest item. Tasks with no epic go last.
func group(items []Item) []Group {
	var out []Group
	index := map[string]int{}
	for _, it := range items {
		id, title := "none", "Not under an epic"
		if it.Issue.ParentIsEpic && it.Issue.ParentKey != "" {
			id, title = "epic-"+strings.ToLower(it.Issue.ParentKey), it.Issue.ParentSummary
		}
		i, ok := index[id]
		if !ok {
			i = len(out)
			index[id] = i
			out = append(out, Group{ID: id, Title: title})
		}
		out[i].Items = append(out[i].Items, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[j].ID == "none" && out[i].ID != "none" })
	return out
}

// ParseDays reads the page's days setting, falling back to the default.
func ParseDays(s string) int {
	for _, d := range DayChoices {
		if s == strconv.Itoa(d) {
			return d
		}
	}
	return DefaultDays
}
