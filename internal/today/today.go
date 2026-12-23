// Package today builds the Today screen: the user's open Jira tasks grouped
// by Engineering Project (EP), with the time already tracked against each
// task today.
package today

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

// epRe finds the EP number at the start of an epic title:
// "EP-82 Pump upgrade", "EP102-26203 ...", "EP-68 - Docs".
var epRe = regexp.MustCompile(`(?i)^\s*EP[-\s]?(\d+)`)

// EPNumber returns the EP number at the start of s, or 0.
func EPNumber(s string) int {
	m := epRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// Task is one row on the Today screen.
type Task struct {
	jira.Issue
	Today   time.Duration // tracked today against this key
	Running bool
}

// Epic is a delivery epic new tasks can be created under.
type Epic struct {
	Key        string
	Summary    string
	ProjectKey string
}

// Group is one EP (or one non-EP epic) on the Today screen.
type Group struct {
	ID      string // stable id for the page, e.g. "ep-82"
	Title   string
	EP      int // 0 for groups that are not an EP
	Epics   []Epic
	Tasks   []Task
	Today   time.Duration
	Roadmap string // the EP's roadmap column in Jira (Now, Next…), "" if none
	// Space and SpaceName are the Jira space's key and name, once
	// SplitBySpace has divided the groups by space.
	Space     string
	SpaceName string
}

// Screen is everything the Today page shows.
type Screen struct {
	Groups []Group
	// RunningKey is the Jira key the running entry is tracking, if any.
	RunningKey string
	Today      time.Duration
}

var statusRank = map[string]int{
	"in progress": 0,
	"up next":     1,
	"to do":       2,
	"inbox":       3,
	"on hold":     4,
}

// SortStatuses orders statuses the way the workflow runs: In Progress,
// Up Next, To Do, Inbox, then On Hold, with any others in between.
func SortStatuses(statuses []string) {
	sort.SliceStable(statuses, func(i, j int) bool {
		if rank(statuses[i]) != rank(statuses[j]) {
			return rank(statuses[i]) < rank(statuses[j])
		}
		return statuses[i] < statuses[j]
	})
}

// StatusRank orders statuses: In Progress, Up Next, To Do, Inbox, On Hold.
func StatusRank(status string) int { return rank(status) }

func rank(status string) int {
	if r, ok := statusRank[strings.ToLower(status)]; ok {
		return r
	}
	return 2
}

// Build groups issues and attaches today's tracked time.
//
// todayEntries should hold the entries that started today (local time),
// including the running one.
func Build(issues []jira.Issue, todayEntries []timelog.Entry, now time.Time) Screen {
	var s Screen
	byKey := map[string]time.Duration{}
	for _, e := range todayEntries {
		d := e.Duration(now)
		s.Today += d
		byKey[e.Key] += d
		if e.Running() {
			s.RunningKey = e.Key
		}
	}

	groups := map[string]*Group{}
	get := func(epicKey, epicSummary string) *Group {
		ep := EPNumber(epicSummary)
		var id, title string
		switch {
		case ep != 0:
			id, title = "ep-"+strconv.Itoa(ep), epicSummary
		case epicKey != "":
			id, title = "epic-"+strings.ToLower(epicKey), epicSummary
		default:
			id, title = "none", "Not under an epic"
		}
		g, ok := groups[id]
		if !ok {
			g = &Group{ID: id, Title: title, EP: ep}
			groups[id] = g
		}
		if epicKey != "" {
			found := false
			for _, e := range g.Epics {
				found = found || e.Key == epicKey
			}
			if !found {
				g.Epics = append(g.Epics, Epic{Key: epicKey, Summary: epicSummary, ProjectKey: projectOf(epicKey)})
			}
		}
		return g
	}

	for _, is := range issues {
		if is.ProjectKey == jira.ProtectedProject {
			continue
		}
		if is.IsEpic {
			get(is.Key, is.Summary) // so a task can be created under it
			continue
		}
		var g *Group
		if is.ParentKey != "" && is.ParentIsEpic {
			g = get(is.ParentKey, is.ParentSummary)
		} else if ep := EPNumber(is.ParentSummary); ep != 0 {
			g = get("", is.ParentSummary) // e.g. a sub-task under an EP task
		} else {
			g = get("", "")
		}
		t := Task{Issue: is, Today: byKey[is.Key], Running: is.Key == s.RunningKey && s.RunningKey != ""}
		g.Tasks = append(g.Tasks, t)
		g.Today += t.Today
	}

	for _, g := range groups {
		sort.SliceStable(g.Tasks, func(i, j int) bool {
			a, b := g.Tasks[i], g.Tasks[j]
			if a.Running != b.Running {
				return a.Running
			}
			if rank(a.Status) != rank(b.Status) {
				return rank(a.Status) < rank(b.Status)
			}
			return a.Updated.After(b.Updated)
		})
		sort.Slice(g.Epics, func(i, j int) bool { return g.Epics[i].Key < g.Epics[j].Key })
		s.Groups = append(s.Groups, *g)
	}
	sort.SliceStable(s.Groups, func(i, j int) bool {
		a, b := s.Groups[i], s.Groups[j]
		if ar, br := groupRank(a), groupRank(b); ar != br {
			return ar < br
		}
		if a.Today != b.Today {
			return a.Today > b.Today
		}
		if (a.ID == "none") != (b.ID == "none") {
			return b.ID == "none"
		}
		return a.EP > b.EP
	})
	return s
}

// groupRank puts the group with the running timer first, then groups with
// tasks In Progress, then the rest, then empty groups.
func groupRank(g Group) int {
	best := 9
	for _, t := range g.Tasks {
		if t.Running {
			return 0
		}
		if r := rank(t.Status) + 1; r < best {
			best = r
		}
	}
	return best
}

func projectOf(key string) string {
	if i := strings.LastIndex(key, "-"); i > 0 {
		return key[:i]
	}
	return ""
}
