package today

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

// ListDays is how many days the Today list shows, today included.
const ListDays = 7

// PickUpMax and InProgressMax cap the side panel's lists, so a long task
// list never fills it.
const (
	PickUpMax     = 5
	InProgressMax = 8
	WeekEPMax     = 5
)

// Wrap-up statuses: what a task worked on today can be moved to.
var WrapStatuses = []string{"In Progress", "On Hold", "Done"}

// ListEntry is one row of the Today list.
type ListEntry struct {
	timelog.Entry
	Context string // the EP ("EP-82") or epic the task is under, "" if unknown
	Status  string // the task's status in Jira, "" if it isn't one of the user's open tasks

	Subtasks, SubtasksDone int // the task's, as they are now
}

// Day is one day of the Today list, newest entry first.
type Day struct {
	Date    time.Time
	IsToday bool
	Entries []ListEntry
	Total   time.Duration
	Unsent  int // stopped entries not in Jira yet
}

// WrapTask is a task worked on today whose status can be changed with one
// click.
type WrapTask struct {
	Key, Summary, Status string
	Moves                []string // statuses it can be moved to
}

// Side is the panel beside the list: tasks the user is likely to start.
type Side struct {
	PickUp     []jira.Issue // tracked lately, latest first
	InProgress []jira.Issue // the user's In Progress tasks not already in PickUp
	Open       int          // all the user's open tasks, shown on Tasks
	General    []jira.Issue // the team's standing tasks
}

// Week is this week's plan as Today shows it.
type Week struct {
	Tasks []jira.Issue // picked and still to do, in the plan's order
	Done  int          // picked and finished
	EPs   []WeekEP
}

// WeekEP is a whole EP in the plan, with the tasks it suggests: the user's
// open ones that weren't picked themselves.
type WeekEP struct {
	N     int
	Title string
	Tasks []jira.Issue
}

// Any reports whether there is anything in the plan to show.
func (w Week) Any() bool { return len(w.Tasks)+w.Done+len(w.EPs) > 0 }

// First is the suggestions shown straight away, and Rest those behind "more".
func (e WeekEP) First() []jira.Issue { return e.Tasks[:min(len(e.Tasks), WeekEPMax)] }
func (e WeekEP) Rest() []jira.Issue  { return e.Tasks[min(len(e.Tasks), WeekEPMax):] }

// TasksOfEP returns the user's own open tasks under an EP, the likeliest to
// start first, leaving out the keys in skip.
func TasksOfEP(n int, mine []jira.Issue, tracked map[string]time.Time, skip []string) []jira.Issue {
	var in []jira.Issue
	keys := map[string]bool{}
	for _, is := range mine {
		if EPNumber(is.ParentSummary) == n && !is.Standing() && !slices.Contains(skip, is.Key) {
			in = append(in, is)
			keys[is.Key] = true
		}
	}
	var out []jira.Issue
	for _, t := range RankWork(in, keys, tracked) {
		out = append(out, t.Issue)
	}
	return out
}

// List is everything the Today tab shows apart from the side panel.
type List struct {
	Days       []Day
	Today      time.Duration
	RunningKey string
	Wrap       []WrapTask
}

// Context is how the list labels a task's place: its EP ("EP-82"), or
// its epic's title when that isn't an EP, or "".
func Context(is jira.Issue) string {
	if is.Standing() {
		return "General"
	}
	if n := EPNumber(is.ParentSummary); n != 0 {
		return "EP-" + strconv.Itoa(n)
	}
	return is.ParentSummary
}

// BuildList groups entries by day, newest first. issues are the user's
// open tasks, for labels and the wrap-up.
func BuildList(entries []timelog.Entry, issues []jira.Issue, now time.Time) List {
	byKey := map[string]jira.Issue{}
	for _, is := range issues {
		byKey[is.Key] = is
	}
	sorted := append([]timelog.Entry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start.After(sorted[j].Start) })

	var l List
	todayStart := dayStart(now)
	idx := map[string]int{}
	for _, e := range sorted {
		ds := dayStart(e.Start.In(now.Location()))
		id := ds.Format("2006-01-02")
		i, ok := idx[id]
		if !ok {
			i = len(l.Days)
			idx[id] = i
			l.Days = append(l.Days, Day{Date: ds, IsToday: ds.Equal(todayStart)})
		}
		d := &l.Days[i]
		le := ListEntry{Entry: e}
		if is, ok := byKey[e.Key]; ok {
			le.Context = Context(is)
			if !is.Standing() {
				le.Status = is.Status
			}
		}
		d.Entries = append(d.Entries, le)
		dur := e.Duration(now)
		d.Total += dur
		if d.IsToday {
			l.Today += dur
		}
		if !e.Running() && e.WorklogID == "" {
			d.Unsent++
		}
		if e.Running() {
			l.RunningKey = e.Key
		}
	}

	// Wrap-up: the user's own tasks worked on today, in the order they
	// were last worked on.
	if len(l.Days) > 0 && l.Days[0].IsToday {
		seen := map[string]bool{}
		for _, e := range l.Days[0].Entries {
			is, ok := byKey[e.Key]
			if !ok || seen[e.Key] || is.Standing() || is.IsEpic || is.ProjectKey == jira.ProtectedProject {
				continue
			}
			seen[e.Key] = true
			w := WrapTask{Key: is.Key, Summary: is.Summary, Status: is.Status}
			for _, st := range WrapStatuses {
				if st != is.Status {
					w.Moves = append(w.Moves, st)
				}
			}
			l.Wrap = append(l.Wrap, w)
		}
	}
	return l
}

// BuildSide picks the side panel's tasks. tracked is when each task was
// last tracked; runningKey is left out, since it's already running, and so
// are the tasks the week's plan shows.
func BuildSide(issues []jira.Issue, tracked map[string]time.Time, runningKey string, week Week) Side {
	var s Side
	byKey := map[string]jira.Issue{}
	for _, is := range issues {
		byKey[is.Key] = is
	}
	type kt struct {
		key string
		at  time.Time
	}
	var recent []kt
	for k, t := range tracked {
		recent = append(recent, kt{k, t})
	}
	sort.Slice(recent, func(i, j int) bool {
		if !recent[i].at.Equal(recent[j].at) {
			return recent[i].at.After(recent[j].at)
		}
		return recent[i].key < recent[j].key
	})
	shown := map[string]bool{runningKey: true}
	for _, is := range week.Tasks {
		shown[is.Key] = true
	}
	for _, ep := range week.EPs {
		for _, is := range ep.Tasks {
			shown[is.Key] = true
		}
	}
	for _, r := range recent {
		is, ok := byKey[r.key] // only open tasks of the user's: finished ones drop off
		if !ok || shown[r.key] || is.Standing() || is.IsEpic {
			continue
		}
		if len(s.PickUp) == PickUpMax {
			break
		}
		shown[r.key] = true
		s.PickUp = append(s.PickUp, is)
	}
	open := 0
	for _, is := range issues {
		switch {
		case is.IsEpic || is.ProjectKey == jira.ProtectedProject:
			continue
		case is.Standing():
			s.General = append(s.General, is)
			continue
		}
		open++
		if shown[is.Key] || rank(is.Status) != 0 || len(s.InProgress) == InProgressMax {
			continue
		}
		shown[is.Key] = true
		s.InProgress = append(s.InProgress, is)
	}
	s.Open = open
	sort.SliceStable(s.General, func(i, j int) bool { return generalRank(s.General[i]) < generalRank(s.General[j]) })
	return s
}

// generalRank orders the General tasks: by number, with the support tasks
// together at the end and "Support: Other" last.
func generalRank(is jira.Issue) int {
	n, _ := strconv.Atoi(is.Key[strings.LastIndex(is.Key, "-")+1:])
	if dept, ok := strings.CutPrefix(is.Summary, "Support:"); ok {
		n += 1_000_000
		if strings.EqualFold(strings.TrimSpace(dept), "Other") {
			n += 1_000_000
		}
	}
	return n
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}
