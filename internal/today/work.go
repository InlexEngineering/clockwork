package today

import (
	"slices"
	"sort"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

// The sections of the "What are you working on?" suggestions, in order.
const (
	WorkPlanned    = "My week"
	WorkRecent     = "Recent"
	WorkInProgress = "In Progress"
	WorkUpNext     = "Up Next"
	WorkUnassigned = "Unassigned"
	WorkOther      = "Your other tasks"
	WorkTeam       = "Teammates' tasks"

	WorkYourEPs = "EPs with your tasks" // only for EPs
)

var workOrder = map[string]int{WorkRecent: 0, WorkInProgress: 1, WorkUpNext: 2, WorkUnassigned: 3, WorkOther: 4, WorkTeam: 5}

// recentLimit is how many recently tracked tasks come first.
const recentLimit = 5

// WorkTask is a task suggested for the timer.
type WorkTask struct {
	jira.Issue
	Section string
}

// RankWork orders open tasks by how likely they are to be the one to start:
// recently tracked, In Progress, Up Next, nobody's, the user's others, then
// teammates'. mine holds the keys of the user's own tasks (and the standing
// ones), tracked when each key was last tracked. Within a section the last
// tracked comes first, then by status, then the last updated.
func RankWork(issues []jira.Issue, mine map[string]bool, tracked map[string]time.Time) []WorkTask {
	var out []WorkTask
	seen := map[string]bool{}
	for _, is := range issues {
		if is.IsEpic || is.IsSubtask || is.ProjectKey == jira.ProtectedProject || is.StatusCategory == "done" || seen[is.Key] {
			continue
		}
		seen[is.Key] = true
		t := WorkTask{Issue: is, Section: WorkOther}
		switch {
		case !mine[is.Key] && is.Assignee != "":
			t.Section = WorkTeam
		case !mine[is.Key]:
			t.Section = WorkUnassigned
		case rank(is.Status) == 0:
			t.Section = WorkInProgress
		case rank(is.Status) == 1:
			t.Section = WorkUpNext
		}
		out = append(out, t)
	}
	less := func(a, b WorkTask) bool {
		if a.Section != b.Section {
			return workOrder[a.Section] < workOrder[b.Section]
		}
		if ta, tb := tracked[a.Key], tracked[b.Key]; !ta.Equal(tb) {
			return ta.After(tb)
		}
		if rank(a.Status) != rank(b.Status) {
			return rank(a.Status) < rank(b.Status)
		}
		return a.Updated.After(b.Updated)
	}
	// Lift the last few tracked tasks to the top, but never a teammate's.
	sort.SliceStable(out, func(i, j int) bool { return tracked[out[i].Key].After(tracked[out[j].Key]) })
	n := 0
	for i := range out {
		if n == recentLimit || tracked[out[i].Key].IsZero() {
			break
		}
		if out[i].Section != WorkTeam {
			out[i].Section = WorkRecent
			n++
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// LiftPlanned puts the tasks planned for this week first, in the plan's
// order.
func LiftPlanned(tasks []WorkTask, planned []string) []WorkTask {
	var first, rest []WorkTask
	for _, k := range planned {
		for _, t := range tasks {
			if t.Key == k {
				t.Section = WorkPlanned
				first = append(first, t)
			}
		}
	}
	for _, t := range tasks {
		if !slices.Contains(planned, t.Key) {
			rest = append(rest, t)
		}
	}
	return append(first, rest...)
}

// WorkEP is an Engineering Project to look for a task in.
type WorkEP struct {
	N       int
	Title   string
	Roadmap string
	Section string
}

// RankEPs orders EPs: those tracked recently, those with the user's tasks,
// then by roadmap column, newest EP first.
func RankEPs(eps []WorkEP, tracked map[int]time.Time, mine map[int]bool) {
	sort.SliceStable(eps, func(i, j int) bool {
		a, b := eps[i], eps[j]
		if ta, tb := tracked[a.N], tracked[b.N]; !ta.Equal(tb) {
			return ta.After(tb)
		}
		if mine[a.N] != mine[b.N] {
			return mine[a.N]
		}
		if ra, rb := RoadmapRank(a.Roadmap), RoadmapRank(b.Roadmap); ra != rb {
			return ra < rb
		}
		return a.N > b.N
	})
}

// SectionEPs groups EPs already in RankEPs order: this week's, in the order
// given, the last few tracked, those with the user's tasks, then the rest by
// roadmap column.
func SectionEPs(eps []WorkEP, planned []int, tracked map[int]time.Time, mine map[int]bool) []WorkEP {
	var week, recent, yours, rest []WorkEP
	for _, n := range planned {
		for _, e := range eps {
			if e.N == n && !slices.ContainsFunc(week, func(w WorkEP) bool { return w.N == n }) {
				e.Section = WorkPlanned
				week = append(week, e)
			}
		}
	}
	for _, e := range eps {
		switch {
		case slices.Contains(planned, e.N):
		case !tracked[e.N].IsZero() && len(recent) < recentLimit:
			e.Section = WorkRecent
			recent = append(recent, e)
		case mine[e.N]:
			e.Section = WorkYourEPs
			yours = append(yours, e)
		default:
			if e.Section = e.Roadmap; e.Section == "" {
				e.Section = NoRoadmap
			}
			rest = append(rest, e)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return RoadmapRank(rest[i].Roadmap) < RoadmapRank(rest[j].Roadmap) })
	return slices.Concat(week, recent, yours, rest)
}
