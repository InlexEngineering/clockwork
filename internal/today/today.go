// Package today builds the Today screen: the user's open Jira tasks grouped
// by Engineering Project (EP), with the Toggl time already tracked against
// each task today.
package today

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

var (
	// epRe finds the EP number at the start of an epic title or Toggl
	// project name: "EP-82 Pump upgrade", "EP102-26203 ...", "EP-68 - Docs".
	epRe = regexp.MustCompile(`(?i)^\s*EP[-\s]?(\d+)`)
	// keyRe finds a Jira key at the start of a time entry description.
	keyRe = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z0-9]+-\d+)\b`)
)

// EPNumber returns the EP number at the start of s, or 0.
func EPNumber(s string) int {
	m := epRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// KeyOf returns the Jira key at the start of a time entry description,
// upper-cased, or "".
func KeyOf(description string) string {
	m := keyRe.FindStringSubmatch(description)
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1])
}

// Description is the time entry description Clockwork uses for a task.
func Description(is jira.Issue) string {
	return is.Key + " " + is.Summary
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
	ID             string // stable id for the page, e.g. "ep-82"
	Title          string
	EP             int // 0 for groups that are not an EP
	TogglProjectID int64
	TogglProject   string
	Epics          []Epic
	Tasks          []Task
	Today          time.Duration
	Roadmap        string // the EP's roadmap column in Jira (Now, Next…), "" if none
}

// Screen is everything the Today page shows.
type Screen struct {
	Groups  []Group
	Running *toggldesktop.Entry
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
// todayEntries should hold the entries that started today (local time).
// projects is used to find each EP's Toggl project.
func Build(issues []jira.Issue, todayEntries []toggldesktop.Entry, running *toggldesktop.Entry, projects []toggldesktop.Project) Screen {
	s := Screen{Running: running}
	if running != nil {
		s.RunningKey = KeyOf(running.Description)
	}

	byKey := map[string]time.Duration{}
	for _, e := range todayEntries {
		s.Today += e.Duration
		if k := KeyOf(e.Description); k != "" {
			byKey[k] += e.Duration
		}
	}

	epProject := map[int]toggldesktop.Project{}
	for _, p := range projects {
		n := EPNumber(p.Name)
		if n == 0 {
			continue
		}
		if cur, ok := epProject[n]; !ok || (!cur.Active && p.Active) {
			epProject[n] = p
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
			if p, ok := epProject[ep]; ok && ep != 0 {
				g.TogglProjectID, g.TogglProject = p.ServerID, p.Name
				g.Title = p.Name
			}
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
