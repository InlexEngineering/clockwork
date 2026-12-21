// Package stale finds the user's open Jira tasks that nobody has tracked
// time against recently, using Toggl Desktop's local history.
package stale

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

// DayChoices are the thresholds the Stale page offers.
var DayChoices = []int{7, 14, 30}

// DefaultDays is how long a task can go without tracked time before it
// counts as stale.
const DefaultDays = 14

// HoldStatus is the status stale tasks are moved to.
const HoldStatus = "On Hold"

// Item is one stale task.
type Item struct {
	Issue       jira.Issue
	LastTracked time.Time // zero if no time is in the history Toggl Desktop keeps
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
	Checked     int       // open tasks that were considered
}

// LastTracked returns, for each Jira key, when time tracked against it last
// ended. An entry counts for a key when its description starts with it.
func LastTracked(entries []toggldesktop.Entry) map[string]time.Time {
	last := map[string]time.Time{}
	for _, e := range entries {
		k := today.KeyOf(e.Description)
		if k == "" {
			continue
		}
		end := e.Start.Add(e.Duration)
		if end.After(last[k]) {
			last[k] = end
		}
	}
	return last
}

// Build lists the issues that are open, not epics, not already on hold, not
// being tracked right now, older than the threshold (when Jira says when they
// were created), and with no time tracked against them within it. The ones
// left alone longest come first.
func Build(issues []jira.Issue, entries []toggldesktop.Entry, runningKey string, now time.Time, days int) Screen {
	s := Screen{Days: days}
	cutoff := now.AddDate(0, 0, -days)
	for _, e := range entries {
		if s.HistoryFrom.IsZero() || e.Start.Before(s.HistoryFrom) {
			s.HistoryFrom = e.Start
		}
	}
	last := LastTracked(entries)
	for _, is := range issues {
		if is.IsEpic || is.StatusCategory == "done" || strings.EqualFold(is.Status, HoldStatus) {
			continue
		}
		if is.ProjectKey == jira.ProtectedProject {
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
